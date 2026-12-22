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
 * B-T13, after the first device test failed to turn on: powered as the
 * original firmware does (the 32.768 kHz sleep clock out on PB26 and
 * HOST_WAKE_BT high while on, BT_PWR untouched), and bt_hci_open() tries
 * other ways before it gives up (a longer boot, the ROM firmware, a
 * slower baud); see there.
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
#include <stdio.h>
#include "string-extra.h"
#include "config.h"
#include "system.h"
#include "kernel.h"
#include "gpio-ingenic.h"
#include "x1000/cpm.h"
#include "uart-x1000.h"
#include "power-erosqnative.h"
#include "thread.h"
#include "file.h"
#include "core_alloc.h"
#include "bt_hci_transport.h"

#define PORT            PORT_UART0
#define BOOT_BAUD       115200      /* the controller's, after any reset */
#define MID_BAUD        2000000     /* B-T13: if 3 Mbaud fails; exact from
                                       the 24 MHz clock, as 3M is (921600
                                       isn't: the UART driver has no
                                       divisor for it) */

/* B-T13: the 32.768 kHz sleep clock (the chip's LPO input). The X1000
 * outputs its RTC clock on PB26 (function 0); CPM_OPCR.ERCS selects the
 * 32.768 kHz oscillator for it instead of EXCLK/512. The RTC itself counts
 * from the oscillator either way (rtc_ingenic.c's divider is 32768) */
#define GPIO_BT_CLK32K  GPIO_PB(26)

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
static bt_hci_step_fn step_log;     /* B-T13 */
static const char *last_step = "none";

/* What goes out, for the UART's DMA: a whole H4 packet */
static uint8_t txbuf[BT_HCI_MAX_PACKET] __attribute__((aligned(32)));
static struct mutex tx_mtx;
static bool tx_busy, tx_wanted;     /* a send in flight; can_send said no */

/* The RX thread, while opened with ops */
static const struct bt_hci_ops *rx_ops;
static volatile bool rx_run;
static unsigned int rx_thread_id;
/* ops->recv runs on it: the host stack's own receive path (Bluedroid
 * allocates and queues there), so far more than DEFAULT_STACK_SIZE (1 KB
 * on MIPS) */
#define RX_STACK_SIZE (8 * 1024)
static long rx_stack[RX_STACK_SIZE / sizeof(long)];
static uint8_t rxbuf[BT_HCI_MAX_PACKET];

void bt_hci_default_options(struct bt_hci_options *o)
{
    o->flow_control = true;
    o->bt_pwr = true;
    o->baud = 3000000;
    o->no_sleep_clock = false;
    o->no_bt_wake = false;
    o->boot_ms = 200;
}

void bt_hci_set_trace(bt_hci_trace_fn fn)
{
    trace = fn;
}

void bt_hci_set_step_log(bt_hci_step_fn fn)
{
    step_log = fn;
}

const char *bt_hci_last_step(void)
{
    return last_step;
}

/* a step starts: remembered for bt_hci_last_step(), and told to the
 * caller's progress callback and the debug log */
static void step_begin(bt_hci_step_fn step, const char *what)
{
    last_step = what;
    if (step)
        step(what);
    if (step_log)
        step_log(what);
}

/* a detail, the debug log's only */
static void note(const char *line)
{
    if (step_log)
        step_log(line);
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

/* B-T13: the sleep clock, on while the chip is; true if it's running */
static bool clk_on;
static bool ercs_was;

static bool sleep_clock(bool on)
{
    if (on && !clk_on)
    {
        ercs_was = jz_readf(CPM_OPCR, ERCS) != 0;
        jz_writef(CPM_OPCR, ERCS(1));
        if (jz_readf(CPM_OPCR, ERCS))
        {
            gpio_set_function(GPIO_BT_CLK32K, GPIOF_DEVICE(0));
            clk_on = true;
        }
    }
    else if (!on && clk_on)
    {
        gpio_set_function(GPIO_BT_CLK32K, GPIOF_INPUT);
        jz_writef(CPM_OPCR, ERCS(ercs_was ? 1 : 0));
        clk_on = false;
    }
    return clk_on;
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
    gpio_set_level(GPIO_HOST_WAKE_BT, 0);
    sleep_clock(false);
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

    step_begin(step, "patch: download mode");
    int r = command_raw(OP_BCM_DOWNLOAD_MINIDRV, NULL, 0, ret, sizeof(ret), HZ);
    if (r < 0)
        return r;
    sleep(HZ / 20);     /* the minidriver starts */

    step_begin(step, "patch: writing");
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
            if (step_log)
            {
                char line[40];
                snprintf(line, sizeof(line), "patch: %d records", records);
                note(line);
            }
            sleep(HZ / 4);      /* it restarts into the patch, at 115200 */
            return records;
        }
        r = command_raw(op, p + at + 3, plen, ret, sizeof(ret), HZ / 2);
        if (r < 0)
        {
            if (step_log)
            {
                char line[64];
                snprintf(line, sizeof(line),
                         "patch: record %d (op %04x) failed: %d, status %02x",
                         records + 1, op, r, r == BT_ERR_STATUS ? ret[0] : 0);
                note(line);
            }
            return r == BT_ERR_STATUS ? BT_ERR_PATCH : r;
        }
        records++;
        at += 3 + plen;
    }
    return BT_ERR_PATCH;        /* no Launch_RAM at the end */
}

/* --- the RX thread ---------------------------------------------------- */

static void rx_thread(void)
{
    while (rx_run)
    {
        uint8_t t;
        /* a short timeout, so a close is noticed */
        int n = receive_raw(&t, rxbuf + 1, sizeof(rxbuf) - 1, HZ / 10);
        if (n > 0 && rx_ops && rx_ops->recv)
        {
            rxbuf[0] = t;
            rx_ops->recv(rxbuf, n + 1);
        }
    }
    thread_exit();
}

static void rx_stop(void)
{
    if (!rx_ops)
        return;
    rx_run = false;
    thread_wait(rx_thread_id);
    rx_ops = NULL;
}

/* --- open, close -------------------------------------------------------- */

int bt_hci_open_ex(const struct bt_hci_ops *ops, const struct bt_hci_options *opt,
                   const uint8_t *patch, size_t patch_len, bt_hci_step_fn step)
{
    struct bt_hci_options defaults;
    uint8_t ret[16];
    int r;

    if (is_open)
        return BT_ERR_STATE;
    step_begin(step, "hardware");
    if (!bt_hci_present())
        return BT_ERR_NO_HW;
    if (!opt)
    {
        bt_hci_default_options(&defaults);
        opt = &defaults;
    }
    mutex_init(&tx_mtx);
    tx_busy = tx_wanted = false;

    step_begin(step, "power on");
    uart_pins(true);
    gpio_set_level(GPIO_BT_REG_ON_HW4, 0);
    /* B-T13: as the original firmware: the sleep clock running and BT_WAKE
     * high before BT_REG_ON, so the controller boots with its LPO and
     * never puts its UART to sleep */
    if (!opt->no_sleep_clock && sleep_clock(true))
        sleep(HZ / 100 + 1);
    if (!opt->no_bt_wake)
        gpio_set_level(GPIO_HOST_WAKE_BT, 1);
    if (opt->bt_pwr)
        gpio_set_level(GPIO_BT_PWR, 1);
    sleep(HZ / 50 + 1);
    uart_init(PORT, BOOT_BAUD);
    uart_on = true;
    uart_set_flow_control(PORT, opt->flow_control);
    cur_baud = BOOT_BAUD;
    gpio_set_level(GPIO_BT_REG_ON_HW4, 1);
    /* it boots from ROM */
    sleep((opt->boot_ms > 0 ? opt->boot_ms : 200) * HZ / 1000 + 1);

    /* B-T13: up to three resets, as a controller that's slow out of its
     * ROM may miss the first */
    step_begin(step, "reset");
    for (int t = 0; t < 3; t++)
    {
        r = command_raw(OP_RESET, NULL, 0, ret, sizeof(ret), HZ);
        if (r >= 0)
            break;
        if (step_log)
        {
            char line[40];
            snprintf(line, sizeof(line), "reset %d: %d", t + 1, r);
            note(line);
        }
    }
    if (r < 0)
        goto fail;

    if (patch && patch_len)
    {
        r = load_patch(patch, patch_len, step);
        if (r < 0)
            goto fail;
        /* back at 115200 in the patched firmware: the host's side too */
        uart_set_baud(PORT, BOOT_BAUD);
        step_begin(step, "reset (patched)");
        r = command_raw(OP_RESET, NULL, 0, ret, sizeof(ret), HZ);
        if (r < 0)
            goto fail;
    }

    if (opt->baud && opt->baud != BOOT_BAUD)
    {
        uint32_t b = opt->baud;
        uint8_t p[6] = { 0, 0, b & 0xff, (b >> 8) & 0xff,
                         (b >> 16) & 0xff, b >> 24 };
        step_begin(step, "baud");
        r = command_raw(OP_BCM_UPDATE_BAUD, p, sizeof(p), ret, sizeof(ret), HZ);
        if (r < 0)
            goto fail;
        uart_set_baud(PORT, opt->baud);
        cur_baud = opt->baud;
        sleep(HZ / 50 + 1);
        /* still talking at the new speed? */
        step_begin(step, "version");
        r = command_raw(OP_READ_LOCAL_VERSION, NULL, 0, ret, sizeof(ret), HZ);
        if (r < 0)
            goto fail;
        if (step_log && r >= 9)
        {
            /* status, HCI version, revision, LMP version, manufacturer,
             * LMP subversion */
            char line[80];
            snprintf(line, sizeof(line), "version: hci %d rev %04x lmp %d "
                     "manufacturer %04x subversion %04x at %d baud",
                     ret[1], ret[2] | ret[3] << 8, ret[4], ret[5] | ret[6] << 8,
                     ret[7] | ret[8] << 8, cur_baud);
            note(line);
        }
    }

    if (ops)
    {
        step_begin(step, "rx thread");
        rx_ops = ops;
        rx_run = true;
        rx_thread_id = create_thread(rx_thread, rx_stack, sizeof(rx_stack), 0,
                                     "bt hci rx" IF_PRIO(, PRIORITY_PLAYBACK)
                                     IF_COP(, CPU));
        if (!rx_thread_id)
        {
            rx_ops = NULL;
            r = BT_ERR_NO_MEM;
            goto fail;
        }
    }
    is_open = true;
    step_begin(step, "open");
    return BT_OK;

fail:
    power_down();
    return r;
}

/* --- B-T13: the open that tries again --------------------------------- */

static char summary[256];

const char *bt_hci_summary(void)
{
    return summary;
}

static void summary_add(const char *fmt, int a, const char *b, int c)
{
    size_t n = strlen(summary);
    if (n < sizeof(summary) - 1)
        snprintf(summary + n, sizeof(summary) - n, fmt, a, b, c);
}

/* is the step one of the patch's? */
static bool in_patch(const char *what)
{
    return !strncmp(what, "patch", 5) || !strcmp(what, "reset (patched)");
}

/* The patch from the card, into memory taken only while it loads; no
 * file: the controller's ROM only. Then the first try as the original
 * firmware powers it (the sleep clock, BT_WAKE high, BT_PWR left low),
 * and after a failure the next one that might get past it:
 *   - no answer to the reset: a 1 s boot, BT_PWR high; then both ways
 *     once more with the sleep clock off;
 *   - the patch refused, or no answer after it: the ROM's firmware;
 *   - the switch to 3 Mbaud, or the version read at it: 2 Mbaud, then
 *     115200 (slow: enough to connect, likely not to stream).
 * At most six tries, a few seconds each with the patch. Each step goes to
 * the step log; summary() says what each try did. */
int bt_hci_open(const struct bt_hci_ops *ops)
{
    if (is_open)
        return BT_ERR_STATE;
    summary[0] = 0;
    step_begin(NULL, "hardware");
    if (!bt_hci_present())
    {
        strlcpy(summary, "no Bluetooth on this hardware revision", sizeof(summary));
        return BT_ERR_NO_HW;
    }
    step_begin(NULL, "patch file");
    uint8_t *patch = NULL;
    ssize_t len = 0;
    int h = 0;
    int fd = open(BT_HCI_PATCH_FILE, O_RDONLY);
    if (fd < 0)
        note("patch file: none, the controller's ROM only");
    else
    {
        off_t size = lseek(fd, 0, SEEK_END);
        lseek(fd, 0, SEEK_SET);
        if (step_log)
        {
            char line[48];
            snprintf(line, sizeof(line), "patch file: %ld bytes", (long)size);
            note(line);
        }
        if (size > 0 && size <= 256 * 1024)
            h = core_alloc(size);
        if (h > 0)
        {
            patch = core_get_data_pinned(h);
            len = read(fd, patch, size);
            if (len != size)
            {
                note("patch file: unreadable, the controller's ROM only");
                len = 0;
            }
        }
        else
            note("patch file: too big or no memory, the ROM only");
        close(fd);
    }

    struct bt_hci_options o;
    bt_hci_default_options(&o);
    o.bt_pwr = false;               /* as the original firmware */
    bool use_patch = len > 0;
    bool tried_long = false, tried_clockless = false;
    int r = BT_ERR_TIMEOUT;
    for (int t = 1; t <= 6; t++)
    {
        if (step_log)
        {
            char line[96];
            snprintf(line, sizeof(line), "try %d: %s, %d baud, sleep clock %s, "
                     "BT_PWR %s, boot %d ms", t, use_patch ? "patched" : "ROM",
                     o.baud ? o.baud : BOOT_BAUD, o.no_sleep_clock ? "off" : "on",
                     o.bt_pwr ? "high" : "low", o.boot_ms);
            note(line);
        }
        r = bt_hci_open_ex(ops, &o, use_patch ? patch : NULL,
                           use_patch ? (size_t)len : 0, NULL);
        const char *at = last_step;
        summary_add("try %d: %s: %d; ", t, r == BT_OK ? "open" : at, r);
        if (r == BT_OK || r == BT_ERR_NO_HW || r == BT_ERR_STATE ||
            r == BT_ERR_NO_MEM)
            break;
        if (in_patch(at) && use_patch)
            use_patch = false;          /* the ROM's firmware */
        else if (!strcmp(at, "baud") || !strcmp(at, "version"))
        {
            if (o.baud == 3000000)
                o.baud = MID_BAUD;
            else if (o.baud)
                o.baud = 0;             /* stay at 115200 */
            else
                break;
        }
        else if (!tried_long)
        {
            tried_long = true;          /* no answer: longer, BT_PWR high */
            o.boot_ms = 1000;
            o.bt_pwr = true;
        }
        else if (!tried_clockless)
        {
            tried_clockless = true;     /* and without the sleep clock */
            o.no_sleep_clock = true;
            o.bt_pwr = false;
        }
        else if (!o.bt_pwr)
            o.bt_pwr = true;
        else
            break;
        sleep(HZ / 10);                 /* off a moment between tries */
    }
    if (r == BT_OK)
    {
        size_t n = strlen(summary);
        snprintf(summary + n, sizeof(summary) - n, "%s, %d baud, sleep clock "
                 "%s, BT_PWR %s", use_patch ? "patched" : "ROM firmware",
                 cur_baud, clk_on ? "on" : "off", o.bt_pwr ? "high" : "low");
    }
    if (h > 0)
    {
        core_put_data_pinned(patch);
        core_free(h);
    }
    return r;
}

void bt_hci_close(void)
{
    rx_stop();
    power_down();
}

/* --- the API ------------------------------------------------------------ */

bool bt_hci_can_send(void)
{
    if (tx_busy)
    {
        tx_wanted = true;
        return false;
    }
    return true;
}

int bt_hci_send(const uint8_t *h4, size_t len)
{
    if (!is_open)
        return BT_ERR_STATE;
    if (len < 1)
        return BT_ERR_FORMAT;
    mutex_lock(&tx_mtx);
    tx_busy = true;
    int r = send_raw(h4[0], h4 + 1, len - 1, HZ);
    tx_busy = false;
    bool wanted = tx_wanted;
    tx_wanted = false;
    mutex_unlock(&tx_mtx);
    if (wanted && rx_ops && rx_ops->can_send)
        rx_ops->can_send();
    return r;
}

int bt_hci_receive(uint8_t *type, uint8_t *buf, size_t size, int timeout)
{
    if (!is_open || rx_ops)
        return BT_ERR_STATE;
    return receive_raw(type, buf, size, timeout);
}

int bt_hci_command(uint16_t opcode, const uint8_t *params, uint8_t plen,
                   uint8_t *ret, size_t retsize, int timeout)
{
    if (!is_open || rx_ops)
        return BT_ERR_STATE;
    return command_raw(opcode, params, plen, ret, retsize, timeout);
}
