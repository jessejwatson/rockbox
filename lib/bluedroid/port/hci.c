/* SPDX-License-Identifier: GPL-2.0-or-later */
/* Bluedroid's HCI driver (esp_bluedroid_attach_hci_driver()) onto the
 * HCI transport, firmware/export/bt_hci_transport.h (B-T01's on the
 * player, apps/quaver_bt_fakehci.c's in the sim). Bluedroid copies what it
 * receives (hci_hal_h4.c, host_recv_pkt_cb()) and returns, as the
 * transport asks: its buffer is valid only during recv. */
#include "config.h"
#include "system.h"
#include "bt_hci_transport.h"
#include "esp_bluedroid_hci.h"
#include "qbt_port.h"

static const esp_bluedroid_hci_driver_callbacks_t *host;
static bool open;               /* the transport, between attach and quiet */

static void on_recv(const uint8_t *h4, size_t len)
{
    if (host && host->notify_host_recv && len <= 0xffff)
        host->notify_host_recv((uint8_t *)h4, (uint16_t)len);
}

static void on_can_send(void)
{
    if (host && host->notify_host_send_available)
        host->notify_host_send_available();
}

static const struct bt_hci_ops transport_ops = {
    .recv = on_recv,
    .can_send = on_can_send,
};

static void drv_send(uint8_t *data, uint16_t len)
{
    if (open)                   /* after quiet: nowhere to go */
        bt_hci_send(data, len);
}

static bool drv_can_send(void)
{
    return open && bt_hci_can_send();
}

static esp_err_t drv_register(const esp_bluedroid_hci_driver_callbacks_t *cb)
{
    host = cb;
    return ESP_OK;
}

static const esp_bluedroid_hci_driver_operations_t driver_ops = {
    .send = drv_send,
    .check_send_available = drv_can_send,
    .register_host_callback = drv_register,
};

/* Powers the controller and loads its patch (inside bt_hci_open()): it's
 * idle when this returns 0. Else the transport's BT_ERR_*. */
int qbt_hci_attach(void)
{
    host = NULL;
    if (!bt_hci_present())
        return BT_ERR_NO_HW;
    int ret = bt_hci_open(&transport_ops);
    if (ret < 0)
        return ret;
    open = true;
    if (esp_bluedroid_attach_hci_driver(&driver_ops) != ESP_OK)
    {
        qbt_hci_quiet();
        return BT_ERR_STATE;
    }
    return 0;
}

/* B-T23: bt_hci_close() ends the RX thread (waiting for a recv in
 * progress) before it returns, so nothing is delivered after this */
void qbt_hci_quiet(void)
{
    if (!open)
        return;
    open = false;
    bt_hci_close();
}

void qbt_hci_detach(void)
{
    qbt_hci_quiet();
    esp_bluedroid_detach_hci_driver();
    host = NULL;
}
