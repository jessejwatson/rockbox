/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Copyright (C) 2007 Jonathan Gordon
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

#include <stdbool.h>
#include <stddef.h>
#include <limits.h>
#include "config.h"
#include "string.h"
#include "lang.h"
#include "action.h"
#include "settings.h"
#include "power.h"
#include "powermgmt.h"
#include "menu.h"
#include "misc.h"
#include "exported_menus.h"
#include "tree.h"
#include "storage.h"
#ifdef HAVE_RECORDING
#include "recording.h"
#endif
#include "yesno.h"
#include "keyboard.h"
#include "screens.h"
#include "plugin.h"
#include "talk.h"
#include "splash.h"
#include "debug_menu.h"
#include "version.h"
#include "time.h"
#include "wps.h"
#include "skin_buffer.h"
#include "disk.h"
#include "root_menu.h" /* quaver: Settings > Advanced */
#include "quaver.h"
#ifdef QUAVER
#include "shortcuts.h" /* quaver: Settings > Advanced > Shortcuts */
#endif

static const struct browse_folder_info config = {ROCKBOX_DIR, SHOW_CFG};
static int show_info(void);
/***********************************/
/*    MANAGE SETTINGS MENU        */

static int reset_settings(void)
{
    static const char *lines[]={ID2P(LANG_ARE_YOU_SURE), ID2P(LANG_RESET)};
    static const char *yes_lines[]={
        ID2P(LANG_SETTINGS),
        ID2P(LANG_RESET_DONE_CLEAR)
    };
    static const char *no_lines[]={
        ID2P(LANG_SETTINGS),
        ID2P(LANG_CANCEL)
    };
    static const struct text_message message={lines, 2};
    static const struct text_message yes_message={yes_lines, 2};
    static const struct text_message no_message={no_lines, 2};

    switch(gui_syncyesno_run(&message, &yes_message, &no_message))
    {
        case YESNO_YES:
            settings_reset();
            settings_save();
            settings_apply(true);
            settings_apply_skins();
            break;
        case YESNO_TMO:
        case YESNO_NO:
            break;
        case YESNO_USB:
            return 1;
    }
    return 0;
}
static int write_settings_file(void* param)
{
    return settings_save_config((intptr_t)param);
}

MENUITEM_FUNCTION_W_PARAM(browse_configs, 0, ID2P(LANG_CUSTOM_CFG),
                          browse_folder, (void*)&config, NULL, Icon_NOICON);
MENUITEM_FUNCTION_W_PARAM(save_settings_item, 0, ID2P(LANG_SAVE_SETTINGS),
                          write_settings_file, (void*)SETTINGS_SAVE_ALL,
                          NULL, Icon_NOICON);
MENUITEM_FUNCTION_W_PARAM(save_theme_item, 0, ID2P(LANG_SAVE_THEME),
                          write_settings_file, (void*)SETTINGS_SAVE_THEME,
                          NULL, Icon_NOICON);
MENUITEM_FUNCTION_W_PARAM(save_sound_item, 0, ID2P(LANG_SAVE_SOUND),
                          write_settings_file, (void*)SETTINGS_SAVE_SOUND,
                          NULL, Icon_NOICON);
MENUITEM_FUNCTION(reset_settings_item, 0, ID2P(LANG_RESET),
                  reset_settings, NULL, Icon_NOICON);

MAKE_MENU(manage_settings, ID2P(LANG_MANAGE_MENU), NULL, Icon_Config,
          &browse_configs, &reset_settings_item,
          &save_settings_item, &save_sound_item, &save_theme_item);
/*    MANAGE SETTINGS MENU        */
/**********************************/

/***********************************/
/*      INFO MENU                  */

static int show_credits(void)
{
    if (plugin_load(VIEWERS_DIR "/credits.rock", NULL) != PLUGIN_OK)
        show_info();
    return 0;
}

static int show_legal(void)
{
    if (plugin_load(VIEWERS_DIR "/text_viewer.rock", ROCKBOX_DIR "/docs/COPYING.txt") != PLUGIN_OK)
        show_info();
    if (plugin_load(VIEWERS_DIR "/text_viewer.rock", ROCKBOX_DIR "/docs/LICENSES.txt") != PLUGIN_OK)
        show_info();
    return 0;
}

#define SIZE_FMT "%s %s"
struct info_data
{
    sector_t size[NUM_VOLUMES];
    sector_t free[NUM_VOLUMES];
    unsigned long name[NUM_VOLUMES];
    bool new_data;
};

enum infoscreenorder
{
    INFO_BATTERY = 0,
    INFO_BUFFER,
#ifdef HAVE_RECORDING
    INFO_REC_DIR_TITLE,
    INFO_REC_DIR,
#endif
    INFO_ROOT_DIR_TITLE,
    INFO_ROOT_DIR,
    INFO_VERSION_TITLE,
    INFO_VERSION,
#if CONFIG_RTC
    INFO_DATE,
    INFO_TIME,
#endif
    INFO_DISK1, /* capacity/free on internal */
    INFO_COUNT
};

/* NOTE:  This code is not quite right for
   (HAVE_MULTIVOLUME && !HAVE_MULTIDRIVE), but there are no
   in-tree matches so.. eh.
*/
static int refresh_data(struct info_data *info)
{
    int i = 0;
#ifdef HAVE_MULTIVOLUME
#ifdef HAVE_MULTIDRIVE
    int max = -1;
    int special = 0;
#endif
    int drive = 0;
    for (i = 0 ; i < NUM_VOLUMES ; i++)
#endif
    {
	volume_size(IF_MV(i,) &info->size[i], &info->free[i]);
#ifdef HAVE_MULTIVOLUME
#ifdef HAVE_MULTIDRIVE
	drive = volume_drive(i);
#endif
	if (drive > 0)
	    info->name[i] = LANG_DISK_NAME_MMC;
	else
#endif
	    info->name[i] = LANG_DISK_NAME_INTERNAL;
#ifdef HAVE_MULTIDRIVE
	if (drive > max) {
	    max = drive;
        } else if (drive < max) {
            if (max == 0) {
                /* Special case, make sure we display a single entry for
                   secondary drive too */
                special = 1;
            }
#endif
#if defined(HAVE_MULTIVOLUME) && (defined(HAVE_HOTSWAP) || defined(HAVE_DIRCACHE) || defined(HAVE_BOOTDATA)) // Is this #ifdef necessary?
            if (volume_partition(i) == -1)
#endif
	    {
#ifdef HAVE_MULTIDRIVE
                if (special)
                    info->name[i] = LANG_DISK_NAME_MMC;
                else
#endif
                    info->name[i] = 0;
#ifdef HAVE_MULTIVOLUME
                break; /* ie stop when we run out of valid partitions */
#endif
            }
#ifdef HAVE_MULTIDRIVE
        }
#endif
    }

    info->new_data = false;
    return i;
}

static int info_speak_item(int selected_item, void * data)
{
    struct info_data *info = (struct info_data*)data;

#if CONFIG_RTC
    struct tm *tm;
#endif
    int i;

    if (info->new_data)
        refresh_data(info);

    switch (selected_item)
    {
        case INFO_VERSION: /* version */
            talk_id(LANG_VERSION, false);
            talk_spell(rbversion, true);
        case INFO_VERSION_TITLE:  /*fallthrough*/
            break;

#if CONFIG_RTC
        case INFO_TIME:
            talk_id(LANG_CURRENT_TIME, false);
            /* fallthrough */
        case INFO_DATE:
            tm = get_time();

            if (!valid_time(tm))
            {
                talk_id(LANG_UNKNOWN, true);
                break;
            }
            if (selected_item == INFO_DATE)
                talk_date(tm, true);
            else
                talk_time(tm, true);

            break;
#endif

#ifdef HAVE_RECORDING
        case INFO_REC_DIR:
            talk_id(LANG_REC_DIR, false);
            if (global_settings.rec_directory[0])
            {
                talk_fullpath(global_settings.rec_directory, true);
            }
        case INFO_REC_DIR_TITLE:  /*fallthrough*/
            break;
#endif
        case INFO_ROOT_DIR:
            talk_id(LANG_DISPLAY_FULL_PATH, false);
            talk_fullpath(root_realpath(), true);
        case INFO_ROOT_DIR_TITLE: /*fallthrough*/
            break;
        case INFO_BUFFER: /* buffer */
        {
            talk_id(LANG_BUFFER_STAT, false);
            long kib = audio_buffer_size() >> 10; /* to KiB */
            output_dyn_value(NULL, 0, kib, kibyte_units, 3, true);
            break;
        }
        case INFO_BATTERY: /* battery */
#if CONFIG_CHARGING == CHARGING_SIMPLE
            /* Only know if plugged */
            if (charger_inserted())
            {
                talk_id(LANG_BATTERY_CHARGE, true);
                if (battery_level() >= 0)
                    talk_value(battery_level(), UNIT_PERCENT, true);
            }
            else
#elif CONFIG_CHARGING >= CHARGING_MONITOR
            /* Go by what power management reports */
            if (charging_state())
            {
                talk_id(LANG_BATTERY_CHARGE, true);
                if (battery_level() >= 0)
                    talk_value(battery_level(), UNIT_PERCENT, true);
            }
            else
#endif /* CONFIG_CHARGING = */
            if (battery_level() >= 0)
            {
                int time_left = battery_time();
                talk_id(LANG_BATTERY_TIME, false);
                talk_value(battery_level(), UNIT_PERCENT, true);
                if (time_left >= 0)
                    talk_value(time_left * 60, UNIT_TIME, true);
            }
            else talk_id(VOICE_BLANK, false);
            break;
        case INFO_DISK1: /* disk 1 */
        default:
            i = selected_item - INFO_DISK1;
            if (info->size[i]) {
                talk_ids(false, info->name[i], LANG_DISK_FREE_INFO);
                output_dyn_value(NULL, 0, info->free[i], kibyte_units, 3, true);
                talk_id(LANG_DISK_SIZE_INFO, true);
                output_dyn_value(NULL, 0, info->size[i], kibyte_units, 3, true);
#ifdef HAVE_MULTIVOLUME
            } else if (info->name[i]) {
                talk_ids(true, info->name[i], LANG_NOT_PRESENT);
#endif
            }
            break;
    }
    return 0;
}

static int info_action_callback(int action, struct gui_synclist *lists)
{
    struct info_data *info = (struct info_data *)lists->data;
    if (info->new_data)
        refresh_data(info);

    char s1[32];
    char s2[32];
#if CONFIG_RTC
    struct tm *tm;
#endif
    if (action == ACTION_STD_CANCEL)
    {
        return action;
    }
    else if (action == ACTION_STD_OK
#ifdef HAVE_HOTSWAP
        || action == SYS_FS_CHANGED
#endif
        )
    {
        action = ACTION_REDRAW;
        info->new_data = true;
        splash(0, ID2P(LANG_SCANNING_DISK));
#if (CONFIG_PLATFORM & PLATFORM_NATIVE)
        for (int i = 0; i < NUM_VOLUMES; i++)
            volume_recalc_free(IF_MV(i));
#endif
        gui_synclist_speak_item(lists);
    }
#if CONFIG_RTC
    else if (action == ACTION_NONE)
    {
        static int last_redraw = 0;
        if (TIME_AFTER(current_tick, last_redraw + HZ*5))
        {
            last_redraw = current_tick;
        }
        else
            return action;
    }
#endif
/* Note: these need to be in the same order as enum infoscreenorder */
    simplelist_reset_lines();
/* INFO_BATTERY */
#if CONFIG_CHARGING == CHARGING_SIMPLE
    /* Only know if plugged */
    if (charger_inserted())
        simplelist_setline(str(LANG_BATTERY_CHARGE));
    else
#elif CONFIG_CHARGING >= CHARGING_MONITOR
    /* Go by what power management reports */
    if (charging_state())
        simplelist_setline(str(LANG_BATTERY_CHARGE));
    else
#endif /* CONFIG_CHARGING = */
    if (battery_level() >= 0)
        simplelist_addline(str(LANG_BATTERY_TIME),
        battery_level(), battery_time() / 60, battery_time() % 60);
    else
        simplelist_setline("Battery n/a"); /* translating worth it? */

/* INFO_BUFFER */
    long kib = audio_buffer_size() >> 10; /* to KiB */
    output_dyn_value(s1, sizeof(s1), kib, kibyte_units, 3, true);
    simplelist_addline("%s %s", str(LANG_BUFFER_STAT), s1);

#ifdef HAVE_RECORDING
/* INFO_REC_DIR_TITLE*/
    simplelist_setline(str(LANG_REC_DIR));
/* INFO_REC_DIR */
    simplelist_setline(global_settings.rec_directory);
#endif

/* INFO_ROOT_DIR_TITLE */
    simplelist_setline(str(LANG_DISPLAY_FULL_PATH));
/* INFO_ROOT_DIR */
    simplelist_setline(root_realpath());
/* INFO_VERSION_TITLE */
    simplelist_setline(str(LANG_VERSION));
/* INFO_VERSION */
    simplelist_setline(rbversion);
#if CONFIG_RTC

    tm = get_time();
    if (valid_time(tm))
    {
/* INFO_DATE */
        simplelist_addline("%s %d %d",
            str(LANG_MONTH_JANUARY + tm->tm_mon),
            tm->tm_mday,
            tm->tm_year+1900);
/* INFO_TIME */
        simplelist_addline("%02d:%02d:%02d %s",
            global_settings.timeformat == 0 ? tm->tm_hour :
                 ((tm->tm_hour + 11) % 12) + 1,
                 tm->tm_min,
                 tm->tm_sec,
                 global_settings.timeformat == 0 ? "" :
                 tm->tm_hour>11 ? "P" : "A");
    }
    else
    {
/* INFO_DATE */
        simplelist_setline(str(LANG_UNKNOWN));
/* INFO_TIME */
        simplelist_setline("--:--:--");
    }
#endif
/* INFO_DISK, capacity/free on internal */
    for (int i = 0; i < NUM_VOLUMES ; i++) {
        if (info->size[i]) {
            output_dyn_value(s1, sizeof s1, info->free[i], kibyte_units, 3, true);
            output_dyn_value(s2, sizeof s2, info->size[i], kibyte_units, 3, true);
            simplelist_addline("%s %s/%s", str(info->name[i]), s1, s2);
#ifdef HAVE_MULTIVOLUME
        } else if (info->name[i]) {
            simplelist_addline("%s %s", str(info->name[i]),
                str(LANG_NOT_PRESENT));
#endif
        }
    }

    return action;
}

static int show_info(void)
{
    struct info_data data = {.new_data = true };
    struct simplelist_info info;
    refresh_data(&data);
    simplelist_info_init(&info, str(LANG_ROCKBOX_INFO), 0, (void*)&data);
    simplelist_setline(str(LANG_WAIT)); /* set a line so list is not empty on load */
    if(global_settings.talk_menu)
         info.get_talk = info_speak_item;
    info.action_callback = info_action_callback;
    return (simplelist_show_list(&info)) ? 1 : 0;
}


MENUITEM_FUNCTION(show_info_item, 0, ID2P(LANG_ROCKBOX_INFO),
                  show_info, NULL, Icon_NOICON);

#if CONFIG_RTC
int time_screen(void* ignored);
MENUITEM_FUNCTION(timedate_item, MENU_FUNC_CHECK_RETVAL, ID2P(LANG_TIME_MENU),
                  time_screen,  NULL, Icon_Menu_setting );
#endif

MENUITEM_FUNCTION(show_credits_item, 0, ID2P(LANG_CREDITS),
                  show_credits, NULL, Icon_NOICON);

MENUITEM_FUNCTION(show_runtime_item, 0, ID2P(LANG_RUNNING_TIME),
                  view_runtime, NULL, Icon_NOICON);

MENUITEM_FUNCTION(debug_menu_item, 0, ID2P(LANG_DEBUG),
                  debug_menu, NULL, Icon_NOICON);

MENUITEM_FUNCTION(show_legal_item, 0, ID2P(LANG_LEGAL_NOTICES),
                  show_legal, NULL, Icon_NOICON);

MAKE_MENU(info_menu, ID2P(LANG_SYSTEM), 0, Icon_System_menu,
          &show_info_item, &show_credits_item,
          &show_runtime_item, &show_legal_item, &debug_menu_item);
/*      INFO MENU                  */
/***********************************/

static int main_menu_config(void)
{
    plugin_load(PLUGIN_APPS_DIR "/main_menu_config.rock", NULL);
    return 0;
}

MENUITEM_FUNCTION(main_menu_config_item, 0, ID2P(LANG_MAIN_MENU),
                  main_menu_config, NULL, Icon_Rockbox);

#ifdef QUAVER
/* quaver: Settings = Appearance / Behaviour / Sound / About / Advanced
 * (USA-T02). Each item is a stock or Quaver setting shown under a plain
 * name; nothing is duplicated. Advanced holds the complete stock Settings
 * menu, unchanged, and the root screens Home doesn't have. */

/* --- Appearance: Light / Dark (+ the schedule), Colours, Theme --- */
MENUITEM_SETTING(quaver_theme_item, &global_settings.quaver_theme, NULL);
MENUITEM_SETTING(quaver_appearance_item, &global_settings.quaver_appearance, NULL);
#if CONFIG_RTC
/* the schedule's times only while Light / Dark is Scheduled; the menu
   asks again after every setting, so they appear as soon as it's picked */
static int quaver_schedule_callback(int action,
                                    const struct menu_item_ex *this_item,
                                    struct gui_synclist *this_list)
{
    (void)this_item; (void)this_list;
    if (action == ACTION_REQUEST_MENUITEM
        && global_settings.quaver_appearance != QUAVER_APPEARANCE_AUTO)
        return ACTION_EXIT_MENUITEM;
    return action;
}
MENUITEM_SETTING(quaver_light_from_item, &global_settings.quaver_light_from,
                 quaver_schedule_callback);
MENUITEM_SETTING(quaver_dark_from_item, &global_settings.quaver_dark_from,
                 quaver_schedule_callback);
#endif
/* Colours: the accent swatches (USA-T03), each shown in its colour */
MENUITEM_FUNCTION(quaver_colours_item, 0, ID2P(LANG_QUAVER_COLOURS),
                  quaver_colours_screen, NULL, Icon_NOICON);
MAKE_MENU(quaver_appearance_menu, ID2P(LANG_QUAVER_APPEARANCE), NULL, Icon_Wps,
          &quaver_appearance_item,
#if CONFIG_RTC
          &quaver_light_from_item, &quaver_dark_from_item,
#endif
          &quaver_colours_item, &quaver_theme_item);

/* --- Behaviour --- */
/* Resume on Power On: "start in screen" is Resume Playback (on) or Home
   (off). Any other start screen, set in Advanced, shows as off. */
static int quaver_resume_on_power_on(void)
{
    bool on = global_settings.start_in_screen == QUAVER_START_WPS;
    bool was = on;
    if (set_bool_options(str(LANG_QUAVER_RESUME_ON_POWER_ON), &on,
                         STR(LANG_ON), STR(LANG_OFF), NULL))
        return MENU_ATTACHED_USB;
    if (on != was)
    {
        global_settings.start_in_screen = on ? QUAVER_START_WPS : QUAVER_START_ROOT;
        settings_save();
    }
    return 0;
}
MENUITEM_FUNCTION(quaver_resume_item, MENU_FUNC_CHECK_RETVAL,
                  ID2P(LANG_QUAVER_RESUME_ON_POWER_ON), quaver_resume_on_power_on,
                  NULL, Icon_NOICON);
/* stock settings under plainer names (see quaver_setting_screen) */
#ifdef HAVE_BACKLIGHT_BRIGHTNESS
static const struct quaver_named_setting quaver_brightness =
    { &global_settings.brightness, LANG_QUAVER_SCREEN_BRIGHTNESS, NULL };
MENUITEM_FUNCTION_W_PARAM(quaver_brightness_item, 0, ID2P(LANG_QUAVER_SCREEN_BRIGHTNESS),
                          quaver_setting_screen, (void*)&quaver_brightness,
                          NULL, Icon_NOICON);
#endif
static const struct quaver_named_setting quaver_backlight =
    { &global_settings.backlight_timeout, LANG_QUAVER_SCREEN_TIMEOUT, NULL };
MENUITEM_FUNCTION_W_PARAM(quaver_backlight_item, 0, ID2P(LANG_QUAVER_SCREEN_TIMEOUT),
                          quaver_setting_screen, (void*)&quaver_backlight,
                          NULL, Icon_NOICON);
static const struct quaver_named_setting quaver_poweroff =
    { &global_settings.poweroff, LANG_QUAVER_AUTO_POWER_OFF, NULL };
MENUITEM_FUNCTION_W_PARAM(quaver_poweroff_item, 0, ID2P(LANG_QUAVER_AUTO_POWER_OFF),
                          quaver_setting_screen, (void*)&quaver_poweroff,
                          NULL, Icon_NOICON);
/* the Sleep Timer picker (B1-T26, apps/quaver_sleep.c), at the timer as
 * it is: Off once it has gone off or been cancelled (Advanced > Sleep
 * Timer); started from there, the time left, rounded up to the next step */
MENUITEM_FUNCTION(quaver_sleep_item, 0, ID2P(LANG_SLEEP_TIMER),
                  quaver_sleep_screen, NULL, Icon_NOICON);
/* fast-spin jump letter on/off (UTL-T05) */
MENUITEM_SETTING(quaver_jump_letter_item, &global_settings.quaver_jump_letter, NULL);
/* Natural / Standard wheel direction (USA-T08) */
MENUITEM_FUNCTION(quaver_scrolling_item, 0, ID2P(LANG_QUAVER_SCROLLING),
                  quaver_scrolling_screen, NULL, Icon_NOICON);
/* quaver: power button (USA-T09): what a short press of POWER does */
MENUITEM_SETTING(quaver_power_button_item, &global_settings.quaver_power_button, NULL);
/* quaver: power button double-press (B1-T92): what two short presses do */
MENUITEM_SETTING(quaver_power_double_item, &global_settings.quaver_power_double, NULL);
/* quaver: Battery Care (DB-T09), the charge limit while plugged in */
MENUITEM_SETTING(quaver_charge_limit_item, &global_settings.quaver_battery_care, NULL);
static int quaver_battery_status_screen(void)
{
    return quaver_battery_status() ? MENU_ATTACHED_USB : 0;
}
MENUITEM_FUNCTION(quaver_battery_status_item, MENU_FUNC_CHECK_RETVAL,
                  ID2P(LANG_QUAVER_BATTERY_STATUS), quaver_battery_status_screen,
                  NULL, Icon_NOICON);
MAKE_MENU(quaver_battery_care_menu, ID2P(LANG_QUAVER_BATTERY_CARE), NULL, Icon_NOICON,
          &quaver_charge_limit_item, &quaver_battery_status_item);
#if CONFIG_RTC
MENUITEM_FUNCTION(quaver_timedate_item, MENU_FUNC_CHECK_RETVAL,
                  ID2P(LANG_QUAVER_DATE_TIME), time_screen, NULL, Icon_Menu_setting);
#endif
/* quaver: the Pomodoro (PT-T01, apps/quaver_pomodoro.c): what happens
 * when it's up. Its screen opens from Home's row (PT-T02). */
MENUITEM_SETTING(quaver_pomodoro_end_item, &global_settings.quaver_pomodoro_end, NULL);
/* quaver: the dial's maximum (PT-T06) */
MENUITEM_SETTING(quaver_pomodoro_max_item, &global_settings.quaver_pomodoro_max, NULL);
/* quaver: keep the screen on while a timer runs on its screen (PT-T16) */
MENUITEM_SETTING(quaver_pomodoro_keep_on_item, &global_settings.quaver_pomodoro_keep_on, NULL);
/* quaver: List Wraparound (B1-T32), stock's setting, Off by default */
MENUITEM_SETTING(quaver_wraparound_item, &global_settings.list_wraparound, NULL);
/* quaver (B1-T90): Behaviour's items grouped into sub-menus, like Battery
 * Care; the settings themselves (ids, values, defaults, config names) are
 * unchanged. Inside a group an item drops the group's word ("End", not
 * "Pomodoro end"): the labels in english.lang are only used here. */
MAKE_MENU(quaver_pomodoro_menu, ID2P(LANG_QUAVER_POMODORO), NULL, Icon_NOICON,
          &quaver_pomodoro_end_item /* PT-T01 */,
          &quaver_pomodoro_max_item /* PT-T06 */,
          &quaver_pomodoro_keep_on_item /* PT-T16 */);
MAKE_MENU(quaver_screen_menu, ID2P(LANG_QUAVER_SCREEN), NULL, Icon_NOICON,
#ifdef HAVE_BACKLIGHT_BRIGHTNESS
          &quaver_brightness_item,
#endif
          &quaver_backlight_item);
MAKE_MENU(quaver_power_menu, ID2P(LANG_QUAVER_POWER_BATTERY), NULL, Icon_NOICON,
          &quaver_poweroff_item,
          &quaver_power_button_item /* quaver: power button (USA-T09) */,
          &quaver_power_double_item /* quaver: double-press (B1-T92) */,
          &quaver_battery_care_menu /* quaver: DB-T09 */);
MAKE_MENU(quaver_lists_menu, ID2P(LANG_QUAVER_LISTS_SCROLLING), NULL, Icon_NOICON,
          &quaver_scrolling_item, &quaver_wraparound_item, &quaver_jump_letter_item);
MAKE_MENU(quaver_behaviour_menu, ID2P(LANG_QUAVER_BEHAVIOUR), NULL, Icon_Config,
          &quaver_resume_item, &quaver_sleep_item,
          &quaver_pomodoro_menu, &quaver_screen_menu, &quaver_power_menu,
          &quaver_lists_menu
#if CONFIG_RTC
          , &quaver_timedate_item
#endif
          );

/* --- About: version, model, storage, battery --- */
static int quaver_about(void)
{
    struct simplelist_info info;
    char version[64] = "";
    char used[16], free_s[16];
    unsigned long size = 0, free = 0;

    int fd = open(ROCKBOX_DIR "/quaver.version", O_RDONLY);
    if (fd >= 0)
    {
        int n = read_line(fd, version, sizeof version);
        close(fd);
        if (n < 0)
            version[0] = '\0';
    }

    simplelist_info_init(&info, str(LANG_QUAVER_ABOUT), 0, NULL);
    simplelist_reset_lines();
    simplelist_addline("%s %s", QUAVER_NAME, version[0] ? version : "-");
    simplelist_addline("Rockbox %s", rbversion);
    simplelist_addline("%s: %s", str(LANG_QUAVER_MODEL), MODEL_NAME);
    volume_size(IF_MV(0,) &size, &free);
    output_dyn_value(used, sizeof used, size - free, kibyte_units, 3, true);
    output_dyn_value(free_s, sizeof free_s, free, kibyte_units, 3, true);
    char storage[48];
    snprintf(storage, sizeof storage, str(LANG_QUAVER_USED_FREE), used, free_s);
    simplelist_addline("%s: %s", str(LANG_QUAVER_STORAGE), storage);
    if (battery_level() >= 0)
        simplelist_addline(str(LANG_BATTERY_TIME),
                           battery_level(), battery_time() / 60, battery_time() % 60);
    return simplelist_show_list(&info) ? MENU_ATTACHED_USB : 0;
}
MENUITEM_FUNCTION(quaver_about_item, MENU_FUNC_CHECK_RETVAL, ID2P(LANG_QUAVER_ABOUT),
                  quaver_about, NULL, Icon_NOICON);
#ifdef QUAVER_BLUETOOTH
/* quaver: Settings > Bluetooth (B-T02), apps/quaver_bt_ui.c: the row says
   Off, On or Connected to <name> */
static char *quaver_bt_item_name(int selected_item, void *data,
                                 char *buffer, size_t buffer_len)
{
    (void)selected_item; (void)data;
    return (char *)quaver_bt_menu_text(buffer, buffer_len);
}
MENUITEM_FUNCTION_DYNTEXT(quaver_bt_item, MENU_FUNC_CHECK_RETVAL,
                          quaver_bt_screen, quaver_bt_item_name, NULL, NULL,
                          NULL, Icon_NOICON);
#endif

/* --- Advanced: the stock Settings menu, then the root screens --- */
/* Files, Plugins, Recent Bookmarks and System open in place
   (quaver_open_root_screen()), so BACK at their top returns here */
static int quaver_root_screen(void *screen)
{
    return quaver_open_root_screen((intptr_t)screen);
}
MENUITEM_FUNCTION_W_PARAM(quaver_files, MENU_FUNC_CHECK_RETVAL,
                          ID2P(LANG_DIR_BROWSER), quaver_root_screen,
                          (void *)GO_TO_FILEBROWSER, NULL, Icon_file_view_menu);
MENUITEM_FUNCTION_W_PARAM(quaver_plugins, MENU_FUNC_CHECK_RETVAL,
                          ID2P(LANG_PLUGINS), quaver_root_screen,
                          (void *)GO_TO_BROWSEPLUGINS, NULL, Icon_Plugin);
MENUITEM_FUNCTION_W_PARAM(quaver_bookmarks, MENU_FUNC_CHECK_RETVAL,
                          ID2P(LANG_BOOKMARK_MENU_RECENT_BOOKMARKS),
                          quaver_root_screen, (void *)GO_TO_RECENTBMARKS,
                          NULL, Icon_Bookmark);
/* Shortcuts opens in place, so BACK returns here; what a shortcut opens
   (a folder, Now Playing, a plugin) goes up to the root menu as before */
static int quaver_shortcuts_screen(void)
{
    int ret = do_shortcut_menu(NULL);
    if (ret == GO_TO_PREVIOUS)
        return 0;
    if (ret == GO_TO_PLUGIN) /* the root menu runs it under the Shortcuts key */
        global_status.last_screen = GO_TO_SHORTCUTMENU;
    return ret;
}
MENUITEM_FUNCTION(quaver_shortcuts, MENU_FUNC_CHECK_RETVAL, ID2P(LANG_SHORTCUTS),
                  quaver_shortcuts_screen, NULL, Icon_Bookmark);
MENUITEM_FUNCTION_W_PARAM(quaver_system, MENU_FUNC_CHECK_RETVAL,
                          ID2P(LANG_SYSTEM), quaver_root_screen,
                          (void *)GO_TO_SYSTEM_SCREEN, NULL, Icon_System_menu);
MAKE_MENU(quaver_advanced, ID2P(LANG_QUAVER_ADVANCED), NULL, Icon_Submenu,
          /* the stock Settings menu (the !QUAVER main_menu_ below) */
          &sound_settings, &playback_settings, &settings_menu_item, &theme_menu,
#ifdef HAVE_RECORDING
          &recording_settings,
#endif
#if CONFIG_RTC
          &timedate_item,
#endif
          &main_menu_config_item, &manage_settings,
          /* the root screens */
          &quaver_files, &quaver_plugins, &quaver_bookmarks, &quaver_shortcuts,
          &quaver_system);
#endif /* QUAVER */

/***********************************/
/*    MAIN MENU                    */

MAKE_MENU(main_menu_, ID2P(LANG_SETTINGS), NULL,
        Icon_Submenu_Entered,
#ifdef QUAVER
        /* quaver: Appearance / Behaviour / Sound / About / Advanced */
        &quaver_appearance_menu, &quaver_behaviour_menu, &quaver_sound_menu,
#ifdef QUAVER_BLUETOOTH
        &quaver_bt_item, /* B-T02 */
#endif
        &quaver_about_item, &quaver_advanced);
#else
        &sound_settings,
        &playback_settings,
        &settings_menu_item, &theme_menu,
#ifdef HAVE_RECORDING
        &recording_settings,
#endif
#if CONFIG_RTC
        &timedate_item,
#endif
        &main_menu_config_item,
        &manage_settings,
        );
#endif /* QUAVER */
/*    MAIN MENU                    */
/***********************************/
