/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * quaver (B-T01): the Bluetooth controller's HCI transport on the Eros Q,
 * hardware revision 4 only: an AzureWave AW-NM372SM module, a Cypress
 * CYW43438 (Broadcom BCM4343A1) on UART0 (PC10-13, RTS/CTS), switched by
 * BT_PWR and BT_REG_ON (gpio-target.h). H4 framing (Bluetooth Core, Vol 4,
 * Part A) over the X1000 UART driver (uart-x1000.c).
 *
 * The controller runs from ROM until it's patched: after an HCI_Reset, the
 * vendor command Download_Minidriver puts it in patch mode, the patch file
 * (a .hcd: a list of HCI command records, Write_RAM then Launch_RAM) is
 * sent record by record, each answered with a Command Complete, and the
 * controller restarts into the patched firmware at 115200 baud. Then an
 * HCI_Reset again and the vendor Update_UART_Baud_Rate to the operating
 * speed.
 *
 * Off by default: nothing powers the chip until bt_hci_open(), and
 * bt_hci_close() leaves BT_REG_ON and BT_PWR low and the UART pins as
 * inputs (an output into an unpowered chip would feed it).
 *
 * This program is free software; you can redistribute it and/or
 * modify it under the terms of the GNU General Public License
 * as published by the Free Software Foundation; either version 2
 * of the License, or (at your option) any later version.
 *
 * This software is distributed on an "AS IS" basis, WITHOUT WARRANTY OF ANY
 * KIND, either express or implied.
 *
 ****************************************************************************/
#include <string.h>
#include "config.h"
#include "system.h"
#include "kernel.h"
#include "gpio-ingenic.h"
#include "uart-x1000.h"
#include "power-erosqnative.h"
#include "bt_hci_transport.h"

#define PORT            PORT_UART0
#define BOOT_BAUD       115200      /* the controller's, after any reset */

/* HCI commands (opcode = OGF << 10 | OCF) */
#define OP_RESET                0x0c03
#define OP_READ_LOCAL_VERSION   0x1001
/* Broadcom vendor commands (OGF 0x3f) */
#define OP_BCM_UPDATE_BAUD      0xfc18  /* 2 bytes 0, then the baud, LE32 */
#define OP_BCM_DOWNLOAD_MINIDRV 0xfc2e
#define OP_BCM_LAUNCH_RAM       0xfc4e  /* the patch's last record */

static bool is_open;
static bool uart_on;
static int cur_baud;
static bt_hci_trace_fn trace;

/* What goes out, for the UART's DMA: a type byte, then at most an ACL
 * header and 1021 bytes (a command is at most 3 + 255) */
static uint8_t txbuf[1 + 4 + 1021] __attribute__((aligned(32)));

void bt_hci_default_options(struct bt_hci_options *o)
{
    o->flow_control = true;
    o->bt_pwr = true;
    o->baud = 3000000;
}

void bt_hci_set_trace(bt_hci_trace_fn fn)
{
    trace = fn;
}

bool bt_hci_present(void)
{
    /* HW4 is the one with the AXP2101 PMU (power-erosqnative.c); earlier
     * revisions wire a different chip */
    return eros_qn_pmu_type == EROS_QN_PMU_AXP2101;
}

bool bt_hci_is_open(void)
{
    return is_open;
}

int bt_hci_baud(void)
{
    return cur_baud;
}

/* The UART's pins: its own function while on, inputs while off */
static void uart_pins(bool on)
{
    int f = on ? GPIOF_DEVICE(0) : GPIOF_INPUT;
    gpio_set_function(GPIO_BT_HCI_RXD, f);
    gpio_set_function(GPIO_BT_HCI_TXD, f);
    gpio_set_function(GPIO_BT_HCI_CTS, f);
    gpio_set_function(GPIO_BT_HCI_RTS, f);
}

static void power_down(void)
{
    if (uart_on)
    {
        uart_deinit(PORT);
        uart_on = false;
    }
    gpio_set_level(GPIO_BT_REG_ON_HW4, 0);
    gpio_set_level(GPIO_BT_PWR, 0);
    uart_pins(false);
    is_open = false;
    cur_baud = 0;
}

/* --- H4 framing --------------------------------------------------------- */

/* n bytes, or BT_ERR_TIMEOUT by the deadline */
static int read_exact(uint8_t *p, size_t n, long deadline)
{
    size_t got = 0;
    while (got < n)
    {
        long left = deadline - current_tick;
        if (left <= 0)
            return BT_ERR_TIMEOUT;
        got += uart_rx_timeout(PORT, p + got, n - got, left);
    }
    return BT_OK;
}

static int send_raw(uint8_t type, const uint8_t *data, size_t len, int timeout)
{
    if (len + 1 > sizeof(txbuf))
        return BT_ERR_FORMAT;
    txbuf[0] = type;
    memcpy(txbuf + 1, data, len);
    if (trace)
        trace(true, type, data, len);
    return uart_tx_timeout(PORT, txbuf, len + 1, timeout) ? BT_OK : BT_ERR_IO;
}

static int receive_raw(uint8_t *type, uint8_t *buf, size_t size, int timeout)
{
    uint8_t t, hdr[4];
    size_t hlen, plen;

    if (timeout <= 0)
        return 0;
    if (uart_rx_timeout(PORT, &t, 1, timeout) == 0)
        return 0;
    /* the rest of a packet follows at once */
    long deadline = current_tick + HZ / 2;
    switch (t)
    {
        case BT_H4_EVENT: hlen = 2; break;
        case BT_H4_ACL:   hlen = 4; break;
        case BT_H4_SCO:   hlen = 3; break;
        default:
            return BT_ERR_FORMAT;   /* out of step: the caller may retry */
    }
    if (read_exact(hdr, hlen, deadline) != BT_OK)
        return BT_ERR_TIMEOUT;
    plen = t == BT_H4_EVENT ? hdr[1] :
           t == BT_H4_ACL ? (size_t)(hdr[2] | hdr[3] << 8) : hdr[2];
    if (hlen + plen > size)
    {
        /* too big for the caller: read and drop it, to stay in step */
        uint8_t sink[32];
        while (plen > 0)
        {
            size_t n = MIN(plen, sizeof(sink));
            if (read_exact(sink, n, deadline) != BT_OK)
                return BT_ERR_TIMEOUT;
            plen -= n;
        }
        return BT_ERR_FORMAT;
    }
    memcpy(buf, hdr, hlen);
    if (read_exact(buf + hlen, plen, deadline) != BT_OK)
        return BT_ERR_TIMEOUT;
    if (trace)
        trace(false, t, buf, hlen + plen);
    *type = t;
    return (int)(hlen + plen);
}

static int command_raw(uint16_t op, const uint8_t *params, uint8_t plen,
                       uint8_t *ret, size_t retsize, int timeout)
{
    static uint8_t ev[BT_HCI_MAX_EVENT];
    uint8_t cmd[3 + 255];
    long deadline = current_tick + timeout;

    cmd[0] = op & 0xff;
    cmd[1] = op >> 8;
    cmd[2] = plen;
    if (plen)
        memcpy(cmd + 3, params, plen);
    int r = send_raw(BT_H4_COMMAND, cmd, 3 + plen, timeout);
    if (r != BT_OK)
        return r;

    while (TIME_BEFORE(current_tick, deadline))
    {
        uint8_t t;
        int n = receive_raw(&t, ev, sizeof(ev), deadline - current_tick);
        if (n == 0)
            break;
        if (n < 0)
        {
            if (n == BT_ERR_TIMEOUT)
                break;
            continue;       /* a packet that didn't parse: keep looking */
        }
        if (t != BT_H4_EVENT)
            continue;
        if (ev[0] == BT_EVT_COMMAND_COMPLETE && n >= 5 &&
            (ev[3] | ev[4] << 8) == op)
        {
            size_t rl = n - 5;
            if (ret && retsize)
                memcpy(ret, ev + 5, MIN(rl, retsize));
            return (rl > 0 && ev[5] != 0) ? BT_ERR_STATUS : (int)rl;
        }
        if (ev[0] == BT_EVT_COMMAND_STATUS && n >= 6 &&
            (ev[4] | ev[5] << 8) == op)
        {
            if (ret && retsize)
                ret[0] = ev[2];
            return ev[2] != 0 ? BT_ERR_STATUS : 1;
        }
    }
    return BT_ERR_TIMEOUT;
}

/* --- the patch ---------------------------------------------------------- */

/* The .hcd's records, each [opcode LE16][length][parameters], are sent as
 * they are; Launch_RAM (the last) restarts the controller, which may not
 * answer it first */
static int load_patch(const uint8_t *p, size_t len, bt_hci_step_fn step)
{
    uint8_t ret[8];
    size_t at = 0;
    int records = 0;

    if (step)
        step("patch: download mode");
    int r = command_raw(OP_BCM_DOWNLOAD_MINIDRV, NULL, 0, ret, sizeof(ret), HZ);
    if (r < 0)
        return r;
    sleep(HZ / 20);     /* the minidriver starts */

    if (step)
        step("patch: writing");
    while (at < len)
    {
        if (at + 3 > len)
            return BT_ERR_PATCH;
        uint16_t op = p[at] | p[at + 1] << 8;
        uint8_t plen = p[at + 2];
        if (at + 3 + plen > len || (op >> 10) != 0x3f)  /* vendor commands only */
            return BT_ERR_PATCH;
        if (op == OP_BCM_LAUNCH_RAM)
        {
            /* answered, or the controller resets first */
            command_raw(op, p + at + 3, plen, ret, sizeof(ret), HZ / 2);
            records++;
            sleep(HZ / 4);      /* it restarts into the patch, at 115200 */
            return records;
        }
        r = command_raw(op, p + at + 3, plen, ret, sizeof(ret), HZ / 2);
        if (r < 0)
            return r == BT_ERR_STATUS ? BT_ERR_PATCH : r;
        records++;
        at += 3 + plen;
    }
    return BT_ERR_PATCH;        /* no Launch_RAM at the end */
}

/* --- open, close -------------------------------------------------------- */

int bt_hci_open(const uint8_t *patch, size_t patch_len,
                const struct bt_hci_options *opt, bt_hci_step_fn step)
{
    struct bt_hci_options defaults;
    uint8_t ret[16];
    int r;

    if (is_open)
        return BT_ERR_STATE;
    if (!bt_hci_present())
        return BT_ERR_NO_HW;
    if (!opt)
    {
        bt_hci_default_options(&defaults);
        opt = &defaults;
    }

    if (step)
        step("power on");
    uart_pins(true);
    gpio_set_level(GPIO_BT_REG_ON_HW4, 0);
    if (opt->bt_pwr)
        gpio_set_level(GPIO_BT_PWR, 1);
    sleep(HZ / 50 + 1);
    gpio_set_level(GPIO_BT_REG_ON_HW4, 1);
    sleep(HZ / 5);          /* the controller boots from ROM */

    uart_init(PORT, BOOT_BAUD);
    uart_on = true;
    uart_set_flow_control(PORT, opt->flow_control);
    cur_baud = BOOT_BAUD;

    if (step)
        step("reset");
    r = command_raw(OP_RESET, NULL, 0, ret, sizeof(ret), HZ);
    if (r < 0)
        goto fail;

    if (patch && patch_len)
    {
        r = load_patch(patch, patch_len, step);
        if (r < 0)
            goto fail;
        /* back at 115200 in the patched firmware: the host's side too */
        uart_set_baud(PORT, BOOT_BAUD);
        if (step)
            step("reset (patched)");
        r = command_raw(OP_RESET, NULL, 0, ret, sizeof(ret), HZ);
        if (r < 0)
            goto fail;
    }

    if (opt->baud && opt->baud != BOOT_BAUD)
    {
        uint32_t b = opt->baud;
        uint8_t p[6] = { 0, 0, b & 0xff, (b >> 8) & 0xff,
                         (b >> 16) & 0xff, b >> 24 };
        if (step)
            step("baud");
        r = command_raw(OP_BCM_UPDATE_BAUD, p, sizeof(p), ret, sizeof(ret), HZ);
        if (r < 0)
            goto fail;
        uart_set_baud(PORT, opt->baud);
        cur_baud = opt->baud;
        sleep(HZ / 50 + 1);
        /* still talking at the new speed? */
        r = command_raw(OP_READ_LOCAL_VERSION, NULL, 0, ret, sizeof(ret), HZ);
        if (r < 0)
            goto fail;
    }

    is_open = true;
    return BT_OK;

fail:
    power_down();
    return r;
}

void bt_hci_close(void)
{
    power_down();
}

/* --- the API ------------------------------------------------------------ */

int bt_hci_send(uint8_t type, const uint8_t *data, size_t len, int timeout)
{
    if (!is_open)
        return BT_ERR_STATE;
    return send_raw(type, data, len, timeout);
}

int bt_hci_receive(uint8_t *type, uint8_t *buf, size_t size, int timeout)
{
    if (!is_open)
        return BT_ERR_STATE;
    return receive_raw(type, buf, size, timeout);
}

int bt_hci_command(uint16_t opcode, const uint8_t *params, uint8_t plen,
                   uint8_t *ret, size_t retsize, int timeout)
{
    if (!is_open)
        return BT_ERR_STATE;
    return command_raw(opcode, params, plen, ret, retsize, timeout);
}
