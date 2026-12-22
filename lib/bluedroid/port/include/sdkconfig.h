/* SPDX-License-Identifier: GPL-2.0-or-later */
/* Quaver's Bluedroid configuration (B-T03): what ESP-IDF's Kconfig would
 * generate. Host only (the controller is reached through bt_hci.h), Classic
 * audio: GAP, SSP and bonding, A2DP source, AVRCP target. No BLE. Options not
 * set here take bluedroid_user_config.h's defaults. */
#ifndef QUAVER_BT_SDKCONFIG_H
#define QUAVER_BT_SDKCONFIG_H

#define CONFIG_BT_ENABLED                       1
#define CONFIG_BT_BLUEDROID_ENABLED             1
#define CONFIG_BT_CLASSIC_ENABLED               1
#define CONFIG_BT_A2DP_ENABLE                   1
#define CONFIG_BT_AVRCP_ENABLED                 1
#define CONFIG_BT_A2DP_SEP_NUM_MAX              2
#define CONFIG_BT_ACL_CONNECTIONS               4
#define CONFIG_BT_MAX_DEVICE_NAME_LEN           32
#define CONFIG_BT_CLASSIC_MAX_RECONNECT_ON_COLLISION 1
#define CONFIG_BT_ALARM_MAX_NUM                 50
#define CONFIG_BT_SMP_MAX_BONDS                 8
/* Kconfig turns SMP on with Classic: BTM's security fields (SSP, bonding)
 * are under SMP_INCLUDED. SMP itself is LE's and isn't built (no BLE):
 * port/smp.c answers the two LE-only calls BTM and BTC make. */
#define CONFIG_BT_SMP_ENABLE                    1
/* BLE-only, off; defined so the API headers (esp_bt_defs.h tests them with
 * #if) don't trip Rockbox's -Wundef in the apps files that include them.
 * bluedroid_user_config.h's #ifdef passes the 0 through: still FALSE */
#define CONFIG_BT_BLE_50_FEATURES_SUPPORTED     0
#define CONFIG_BT_BLE_HIGH_DUTY_ADV_INTERVAL    0

/* threads: see lib/bluedroid/port/freertos.c for the Rockbox priorities */
#define CONFIG_FREERTOS_NUMBER_OF_CORES         1
#define CONFIG_BT_BLUEDROID_PINNED_TO_CORE      0
#define CONFIG_BT_BTC_TASK_STACK_SIZE           (12 * 1024)
#define CONFIG_BT_BTU_TASK_STACK_SIZE           (12 * 1024)

/* logging: warnings and errors (bt_trace.h levels: 1 error, 2 warning) */
#define CONFIG_BT_LOG_HCI_TRACE_LEVEL           2
#define CONFIG_BT_LOG_BTM_TRACE_LEVEL           2
#define CONFIG_BT_LOG_L2CAP_TRACE_LEVEL         2
#define CONFIG_BT_LOG_SDP_TRACE_LEVEL           2
#define CONFIG_BT_LOG_GAP_TRACE_LEVEL           2
#define CONFIG_BT_LOG_AVDT_TRACE_LEVEL          2
#define CONFIG_BT_LOG_AVCT_TRACE_LEVEL          2
#define CONFIG_BT_LOG_AVRC_TRACE_LEVEL          2
#define CONFIG_BT_LOG_A2D_TRACE_LEVEL           2
#define CONFIG_BT_LOG_APPL_TRACE_LEVEL          2
#define CONFIG_BT_LOG_BTC_TRACE_LEVEL           2
#define CONFIG_BT_LOG_BTIF_TRACE_LEVEL          2
#define CONFIG_BT_LOG_OSI_TRACE_LEVEL           2
#define CONFIG_LOG_DEFAULT_LEVEL                2

/* B-T16: one more security record than upstream counts for what's built
 * (bt_target.h's sum, kept as it is): AirPods' AAP channel
 * (port/aap.c). Expanded where it's used, after bt_target.h defined the
 * parts; bt_target.h only defines it when this doesn't. */
#define BTM_SEC_MAX_SERVICE_RECORDS (BTM_SDP_SEC_SERVICE_RECORDS + BTM_AG_SEC_SERVICE_RECORDS     \
   + BTM_AVCT_SEC_SERVICE_RECORDS + BTM_AVDT_SEC_SERVICE_RECORDS + BTM_GAP_SEC_SERVICE_RECORDS    \
   + BTM_HIDD_SEC_SERVICE_RECORDS  + BTM_GATT_SEC_SERVICE_RECORDS + BTM_PBA_SEC_SERVICE_RECORDS   \
   + BTM_HIDH_SEC_SERVICE_RECORDS + BTM_SEC_DEV_SERVICE_RECORDS + BTM_HF_SEC_SERVICE_RECORDS      \
   + BTM_JV_SEC_SERVICE_RECORDS + BTM_AC_VA_SEC_SERVICE_RECORDS + 1)

#endif
