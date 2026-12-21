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
#include <stdio.h>
#include <stdlib.h>
#include <stdbool.h>
#include "string-extra.h"
#include "config.h"
#include "appevents.h"
#include "menu.h"
#include "root_menu.h"
#include "lang.h"
#include "settings.h"
#include "screens.h"
#include "kernel.h"
#include "debug.h"
#include "misc.h"
#include "open_plugin.h"
#include "rolo.h"
#include "powermgmt.h"
#include "power.h"
#include "talk.h"
#include "audio.h"
#include "shortcuts.h"

#ifdef HAVE_HOTSWAP
#include "storage.h"
#include "mv.h"
#endif
/* gui api */
#include "list.h"
#include "splash.h"
#include "action.h"
#include "yesno.h"
#include "viewport.h"

#include "tree.h"
#if CONFIG_TUNER
#include "radio.h"
#endif
#ifdef HAVE_RECORDING
#include "recording.h"
#endif
#include "wps.h"
#include "bookmark.h"
#include "playlist.h"
#include "playlist_viewer.h"
#include "playlist_catalog.h"
#include "menus/exported_menus.h"
#ifdef HAVE_RTC_ALARM
#include "rtc.h"
#endif
#ifdef HAVE_TAGCACHE
#include "tagcache.h"
#include "tagtree.h"
#endif
#include "language.h"
#include "plugin.h"
#include "disk.h"
#include "quaver.h" /* quaver: root menu defaults */

struct root_items {
    int (*function)(void* param);
    void* param;
    const struct menu_item_ex *context_menu;
};
static int next_screen = GO_TO_ROOT; /* holding info about the upcoming screen
                                        * which is the current screen for the
                                        * rest of the code after load_screen
                                        * is called */
static int last_screen = GO_TO_ROOT; /* unfortunatly needed so we can resume
                                        or goto current track based on previous
                                        screen */

#ifdef QUAVER
/* quaver: the screen Now Playing was opened from, where its BACK returns
 * (Home after a resume at power on or Player, the list a song was played
 * from, Settings after hold BACK there) */
static int wps_from = GO_TO_ROOT;
#endif
static int previous_music = GO_TO_WPS; /* Toggles behavior of the return-to
                                        * playback-button depending
                                        * on FM radio */

#if (CONFIG_TUNER)
static void rootmenu_start_playback_callback(unsigned short id, void *param)
{
    (void) id; (void) param;
    /* Cancel FM radio selection as previous music. For cases where we start
       playback without going to the WPS, such as playlist insert or
       playlist catalog. */
    previous_music = GO_TO_WPS;
}
#endif

static char current_track_path[MAX_PATH];
static void rootmenu_track_changed_callback(unsigned short id, void* param)
{
    (void)id;
    struct mp3entry *id3 = ((struct track_event *)param)->id3;
    strmemccpy(current_track_path, id3->path, MAX_PATH);
}
#if defined(QUAVER) && defined(HAVE_TAGCACHE)
/* quaver (KM-T02): Kids Mode browsed the database (it shares the tree
 * context and the database browser's state): Music opens at its top */
static bool quaver_db_forget;
#endif
static int browser(void* param)
{
    int ret_val;
#ifdef HAVE_TAGCACHE
    struct tree_context* tc = tree_get_context();
#endif
    int filter = SHOW_SUPPORTED;
    char folder[MAX_PATH] = "/";
    /* stuff needed to remember position in file browser */
    /*static char last_folder[MAX_PATH] = "/"*/
    char *last_folder = global_status.browse_last_folder;

    /* and stuff for the database browser */
#ifdef HAVE_TAGCACHE
    static int last_db_dirlevel = 0, last_db_selection = 0, last_ft_dirlevel = 0;
#endif

    switch ((intptr_t)param)
    {
        case GO_TO_FILEBROWSER:
            filter = global_settings.dirfilter;
            if (global_settings.browse_current &&
                    last_screen == GO_TO_WPS &&
                    current_track_path[0])
            {
                strcpy(folder, current_track_path);
            }
            else if (!strcmp(last_folder, "/"))
            {
                strcpy(folder, global_settings.start_directory);
            }
            else
            {
#ifdef HAVE_HOTSWAP
                bool in_hotswap = false;
                /* handle entering an ejected drive */
                int i;
                for (i = 0; i < NUM_VOLUMES; i++)
                {
                    char vol_string[VOL_MAX_LEN + 1];
                    if (!volume_removable(i))
                        continue;
                    get_volume_name(i, vol_string);
                    /* test whether we would browse the external card */
                    if (!volume_present(i) &&
                            (strstr(last_folder, vol_string)
#ifdef HAVE_HOTSWAP_STORAGE_AS_MAIN
                                                                || (i == 0)
#endif
                                                                ))
                    {   /* leave folder as "/" to avoid crash when trying
                         * to access an ejected drive */
                        strcpy(folder, "/");
                        in_hotswap = true;
                        break;
                    }
                }
                if (!in_hotswap)
#endif /*HAVE_HOTSWAP*/
                    strcpy(folder, last_folder);
            }
            push_current_activity(ACTIVITY_FILEBROWSER);
        break;
#ifdef HAVE_TAGCACHE
        case GO_TO_DBBROWSER:
            if (!tagcache_is_usable())
            {
                bool reinit_attempted = false;

                /* Now display progress until it's ready or the user exits */
                while(!tagcache_is_usable())
                {
                    struct tagcache_stat *stat = tagcache_get_stat();

                    /* Allow user to exit */
                    if (action_userabort(HZ/2))
                        break;

                    /* Maybe just needs to reboot due to delayed commit */
                    if (stat->commit_delayed)
                    {
                        splash(HZ*2, ID2P(LANG_PLEASE_REBOOT));
                        break;
                    }

                    /* Check if ready status is known */
                    if (!stat->readyvalid)
                    {
                        splash(0, ID2P(LANG_TAGCACHE_BUSY));
                        continue;
                    }

                    /* Re-init if required */
                    if (!reinit_attempted && !stat->ready &&
                        stat->processed_entries == 0 && stat->commit_step == 0)
                    {
                        /* Prompt the user */
                        reinit_attempted = true;
                        static const char *lines[]={
                            ID2P(LANG_TAGCACHE_BUSY), ID2P(LANG_TAGCACHE_FORCE_UPDATE)};
                        static const struct text_message message={lines, 2};
                        if(gui_syncyesno_run(&message, NULL, NULL) == YESNO_NO)
                            break;
                        clear_screen_buffer(false);

                        /* Start initialisation */
                        tagcache_rebuild();
                    }

                    /* Display building progress */
                    static long talked_tick = 0;
                    if(global_settings.talk_menu &&
                       (talked_tick == 0
                        || TIME_AFTER(current_tick, talked_tick+7*HZ)))
                    {
                        talked_tick = current_tick;
                        if (stat->commit_step > 0)
                        {
                            talk_id(LANG_TAGCACHE_INIT, false);
                            talk_number(stat->commit_step, true);
                            talk_id(VOICE_OF, true);
                            talk_number(tagcache_get_max_commit_step(), true);
                        } else if(stat->processed_entries)
                        {
                            talk_number(stat->processed_entries, false);
                            talk_id(LANG_BUILDING_DATABASE, true);
                        }
                    }
                    if (stat->commit_step > 0)
                    {
                        /* (prevent redundant voicing by splash_progress */
                        bool tmp = global_settings.talk_menu;
                        global_settings.talk_menu = false;

                        if (lang_is_rtl())
                        {
                            splash_progress(stat->commit_step,
                                            tagcache_get_max_commit_step(),
                                            "[%d/%d] %s", stat->commit_step,
                                            tagcache_get_max_commit_step(),
                                            str(LANG_TAGCACHE_INIT));
                        }
                        else
                        {
                            splash_progress(stat->commit_step,
                                            tagcache_get_max_commit_step(),
                                            "%s [%d/%d]", str(LANG_TAGCACHE_INIT),
                                            stat->commit_step,
                                            tagcache_get_max_commit_step());
                        }
                        global_settings.talk_menu = tmp;
                    }
                    else
                    {
                        splashf(0, str(LANG_BUILDING_DATABASE),
                                   stat->processed_entries); /* (voiced above) */
                    }
                }
            }
            if (!tagcache_is_usable())
                return GO_TO_PREVIOUS;
#ifdef QUAVER
            /* quaver (UTL-T26): ready stays true while the boot update
             * commits, but every search is refused until it ends, so wait
             * here with the commit's progress; BACK goes Home */
            if (tagcache_get_commit_step() > 0 && !quaver_db_wait())
                return GO_TO_PREVIOUS;
#endif
            if (tagtree_reload_if_pending(tc))
            {
                last_db_dirlevel = 0;
                last_db_selection = 0;
            }
            if (!tagtree_ready())
            {
                splashf(HZ*3, "%s\n%s", str(LANG_FILE_NOT_FOUND),
                        ROCKBOX_DIR "/tagnavi.config");
                return GO_TO_PREVIOUS;
            }
            filter = SHOW_ID3DB;
#ifdef QUAVER
            if (quaver_db_forget)
            {
                quaver_db_forget = false;
                last_db_dirlevel = 0;
                last_db_selection = 0;
            }
#endif
            last_ft_dirlevel = tc->dirlevel;
            tc->dirlevel = last_db_dirlevel;
            tc->selected_item = last_db_selection;
#ifdef QUAVER
            /* quaver (B1-T58): Music opens on its resume card, so one OK
             * resumes */
            if (last_db_dirlevel == 0 && quaver_card_load(QUAVER_CARD_MUSIC))
                tc->selected_item = 0;
#endif
            push_current_activity(ACTIVITY_DATABASEBROWSER);
        break;
#endif /*HAVE_TAGCACHE*/
    }

    struct browse_context browse = {
        .dirfilter = filter,
        .icon = Icon_NOICON,
        .root = folder,
    };

    ret_val = rockbox_browse(&browse);

    if (ret_val == GO_TO_WPS
        || ret_val == GO_TO_PREVIOUS_MUSIC
        || ret_val == GO_TO_PLUGIN)
        pop_current_activity_without_refresh();
    else
        pop_current_activity();

    switch ((intptr_t)param)
    {
        case GO_TO_FILEBROWSER:
            if (!get_current_file(last_folder, MAX_PATH) ||
                (!strchr(&last_folder[1], '/') &&
                 global_settings.start_directory[1] != '\0'))
            {
                last_folder[0] = '/';
                last_folder[1] = '\0';
            }
        break;
#ifdef HAVE_TAGCACHE
        case GO_TO_DBBROWSER:
            last_db_dirlevel = tc->dirlevel;
            last_db_selection = tc->selected_item;
            tc->dirlevel = last_ft_dirlevel;
        break;
#endif
    }
    return ret_val;
}

#ifdef HAVE_RECORDING
static int recscrn(void* param)
{
    (void)param;
    recording_screen(false);
    return GO_TO_ROOT;
}
#endif
#ifdef QUAVER
/* quaver (SFS-T01, SFS-T12): a Sound has its own Now Playing. In Kids
 * Mode only with sounds on the kids Home (SFS-T05; one playing is
 * allowed). A mix (SM board) will have it too: quaver_mix_current(). */
static bool sounds_now_playing(void)
{
    return (!quaver_kids_active() || quaver_sounds_available()) &&
           quaver_sounds_playing();
}

/* quaver (SFS-T12): Now Playing, whichever it is: Sounds' for a Sound,
 * Line's (the WPS) otherwise. Every way in reaches it through wpsscrn()
 * (GO_TO_WPS, GO_TO_PREVIOUS_MUSIC): Home's card, hold BACK anywhere,
 * the Now Playing menu, after USB, the resume waits. Both end the same
 * way: BACK is GO_TO_PREVIOUS_BROWSER, where it was opened from
 * (wps_from). */
static int quaver_open_now_playing(void)
{
    if (sounds_now_playing())
        return quaver_sounds_now_playing();
    return gui_wps_show();
}
#endif

static int wpsscrn(void* param)
{
    int ret_val = GO_TO_PREVIOUS;
    int audstatus = audio_status();
    (void)param;
#ifdef QUAVER
    /* quaver (SFS-T01): a Sound's Now Playing isn't the WPS activity (the
     * Pomodoro return and the skins look for that). B1-T74, B1-T78: if it
     * closed as playback's memory was taken, back in it after the wait. */
    if (sounds_now_playing())
    {
        do
            ret_val = quaver_open_now_playing();
        while (ret_val == GO_TO_PREVIOUS_BROWSER &&
               quaver_resume_after_commit() && sounds_now_playing());
        return ret_val;
    }
    /* a sound's playlist isn't resumed here: Sounds opens instead */
    if ((!quaver_kids_active() || quaver_sounds_available()) &&
        !audstatus && quaver_sounds_was_last())
        return GO_TO_QUAVER_SOUNDS;
#endif
    push_current_activity(ACTIVITY_WPS);

#ifdef HAVE_PITCHCONTROL
    if (!audstatus)
    {
        sound_set_pitch(global_status.resume_pitch);
        dsp_set_timestretch(global_status.resume_speed);
    }
#endif

    if (audstatus)
    {
        talk_shutup();
        ret_val = gui_wps_show();
    }
    else if (global_status.resume_index != -1)
    {
        DEBUGF("Resume index %d crc32 %lX offset %lX\n",
               global_status.resume_index,
               (unsigned long)global_status.resume_crc32,
               (unsigned long)global_status.resume_offset);
#ifdef QUAVER
        /* quaver (B1-T81): not without room for playback (a commit's
         * leftovers would let the playlist resume, then playback panics) */
        bool room = quaver_playback_room();
        if (room && playlist_resume() != -1)
#else
        if (playlist_resume() != -1)
#endif
        {
            playlist_resume_track(global_status.resume_index,
                global_status.resume_crc32,
                global_status.resume_elapsed,
                global_status.resume_offset);
#ifdef QUAVER
            /* quaver (KM-T01): Kids Mode didn't let it play: Home */
            if (quaver_kids_active() && !audio_status())
                ret_val = GO_TO_ROOT;
            else
#endif
            ret_val = gui_wps_show();
        }
#ifdef QUAVER
        /* quaver (UTL-T22): no memory for it, as while a database commit
         * holds it all after a sync: "Resuming…" until there is; BACK
         * browses meanwhile, and it then resumes in the background */
        else if ((!room || quaver_playlist_resume_oom()) && quaver_resume_wait())
            ret_val = quaver_kids_active() && !audio_status() ? /* KM-T01 */
                      GO_TO_ROOT : gui_wps_show();
        else if (quaver_resume_pending()) /* (UTL-T29) BACK: Home */
            ret_val = GO_TO_ROOT;
        else /* quaver: the playlist can't be resumed: open Music */
            ret_val = GO_TO_DBBROWSER;
#endif
    }
#ifdef QUAVER
    /* quaver: Player with nothing to resume (fresh install, empty or
       finished playlist) opens Music instead of an empty screen */
    else
        ret_val = GO_TO_DBBROWSER;
#else
    else if (!file_exists(PLAYLIST_CONTROL_FILE))
        splash(HZ*2, ID2P(LANG_NOTHING_TO_RESUME));
    else if (yesno_pop(ID2P(LANG_REPLAY_FINISHED_PLAYLIST)) &&
             playlist_resume() != -1)
    {
        playlist_start(0, 0, 0);
        ret_val = gui_wps_show();
    }
#endif

#ifdef QUAVER
    /* quaver (B1-T74): Now Playing closed as playback stopped
     * (do_wps_exit(), the only GO_TO_PREVIOUS* here), and a database
     * commit took the memory it played from: back in Now Playing after it,
     * not Home. Not after BACK in UTL-T22's wait (GO_TO_ROOT). */
    while ((ret_val == GO_TO_PREVIOUS || ret_val == GO_TO_PREVIOUS_BROWSER)
           && quaver_resume_after_commit())
        ret_val = quaver_open_now_playing(); /* SFS-T12: a Sound's, if so */
#endif

    if (ret_val == GO_TO_PLAYLIST_VIEWER
        || ret_val == GO_TO_PLUGIN
        || ret_val == GO_TO_WPS
        || ret_val == GO_TO_PREVIOUS_MUSIC
        || ret_val == GO_TO_PREVIOUS_BROWSER
        || (ret_val == GO_TO_PREVIOUS
               && (last_screen == GO_TO_MAINMENU /* Settings */
                || last_screen == GO_TO_BROWSEPLUGINS
                || last_screen == GO_TO_SYSTEM_SCREEN
                || last_screen == GO_TO_PLAYLISTS_SCREEN)))
    {
        pop_current_activity_without_refresh();
    }
    else
        pop_current_activity();

    return ret_val;
}
#if CONFIG_TUNER
static int radio(void* param)
{
    (void)param;
    radio_screen();
    return GO_TO_ROOT;
}
#endif

#ifdef QUAVER
/* quaver (B1-T51): Home → Podcasts. BACK there, or no shows, goes Home
 * (not GO_TO_PREVIOUS, which after Now Playing's BACK would be Now
 * Playing again) */
static int podcasts_screen(void *param)
{
    (void)param;
    int ret = quaver_podcasts_screen();
    return ret == GO_TO_PREVIOUS ? GO_TO_ROOT : ret;
}

/* quaver (DB-T14): Home → Daily Briefing: no list, the latest plays in
 * Now Playing (or Home again if it couldn't) */
static int briefing_screen(void *param)
{
    (void)param;
    return quaver_briefing_play();
}

/* quaver (KM-T02): Home's Kids Mode row, and Leave Kids Mode on the kids
 * Home (quaver_kids_screen(), KM-T01, asks and goes Home) */
static int kids_screen(void *param)
{
    (void)param;
    /* SFS-T12: hold BACK in its menu: Now Playing, as from other menus */
    if (quaver_kids_screen() == GO_TO_PREVIOUS_MUSIC)
        return GO_TO_WPS;
    return GO_TO_ROOT;
}

/* quaver (PT-T02): Home → Pomodoro, the timer's screen (PT-T01) */
static int pomodoro_screen(void *param)
{
    (void)param;
    quaver_pomodoro_open();
    /* SFS-T12: hold BACK there: the player page (BACK on it comes back) */
    return quaver_pomodoro_np_take() ? GO_TO_WPS : GO_TO_ROOT;
}

#ifdef HAVE_TAGCACHE
/* quaver (KM-T02): Home → Music while Kids Mode is on */
static int kids_music_screen(void *param)
{
    (void)param;
    return quaver_kids_music_screen();
}

/* An allowed artist (album NULL) or album opened in the database browser,
 * as browser() opens Music: GO_TO_PREVIOUS (BACK at the top), or where to */
int quaver_kids_browse(const char *artist, const char *album)
{
    struct tree_context *tc = tree_get_context();
    int ret;

    if (!tagcache_is_usable()
        || (tagcache_get_commit_step() > 0 && !quaver_db_wait()))
    {
        splash(HZ * 2, ID2P(LANG_TAGCACHE_BUSY));
        return GO_TO_PREVIOUS;
    }
    tagtree_reload_if_pending(tc);
    if (!tagtree_ready())
        return GO_TO_PREVIOUS;

    int ft_dirlevel = tc->dirlevel;
    quaver_db_forget = true;
    ret = quaver_tagtree_kids_open(tc, artist, album);
    if (ret < 0)
    {
        tc->dirlevel = ft_dirlevel;
        if (ret == -2)
            splash(HZ * 2, ID2P(LANG_TAGCACHE_BUSY));
        else
            splash(HZ * 2, "It's not on this player any more");
        return GO_TO_PREVIOUS;
    }
    struct browse_context browse = {
        .dirfilter = SHOW_ID3DB,
        .icon = Icon_NOICON,
        .root = "/",
    };
    push_current_activity(ACTIVITY_DATABASEBROWSER);
    ret = rockbox_browse(&browse);
    if (ret == GO_TO_WPS || ret == GO_TO_PREVIOUS_MUSIC || ret == GO_TO_PLUGIN)
        pop_current_activity_without_refresh();
    else
        pop_current_activity();
    quaver_tagtree_kids_close(tc);
    tc->dirlevel = ft_dirlevel;
    if (ret == GO_TO_PREVIOUS_MUSIC)    /* hold BACK: Now Playing */
        ret = GO_TO_WPS;
    return ret;
}
#endif /* HAVE_TAGCACHE */
/* quaver (SFS-T01): Home → Sounds, its list and its own Now Playing */
static int sounds_screen(void *param)
{
    (void)param;
    int ret = quaver_sounds_screen();
    return ret == GO_TO_PREVIOUS ? GO_TO_ROOT : ret;
}
#endif

static int miscscrn(void * param)
{
    const struct menu_item_ex *menu = (const struct menu_item_ex*)param;
    int result = do_menu(menu, NULL, NULL, false);
    switch (result)
    {
#ifdef QUAVER
        /* quaver: Settings > Advanced opens these root screens */
        case GO_TO_FILEBROWSER:
        case GO_TO_BROWSEPLUGINS:
        case GO_TO_SYSTEM_SCREEN:
        case GO_TO_RECENTBMARKS:
        case GO_TO_SHORTCUTMENU: /* quaver: Shortcuts left Home */
#endif
        case GO_TO_PLUGIN:
        case GO_TO_PLAYLIST_VIEWER:
        case GO_TO_WPS:
        case GO_TO_PREVIOUS_MUSIC:
            return result;
        default:
            return GO_TO_ROOT;
    }
}


static int playlist_view_catalog(void * param)
{
    (void)param;
    push_current_activity(ACTIVITY_PLAYLISTBROWSER);
    bool item_was_selected = catalog_view_playlists();

    if (item_was_selected)
    {
        pop_current_activity_without_refresh();
        return GO_TO_WPS;
    }
    pop_current_activity();
    return GO_TO_ROOT;
}

static int playlist_view(void * param)
{
    (void)param;
    int val;

    val = playlist_viewer();
    switch (val)
    {
        case PLAYLIST_VIEWER_MAINMENU:
        case PLAYLIST_VIEWER_USB:
            return GO_TO_ROOT;
        case PLAYLIST_VIEWER_OK:
            return GO_TO_PREVIOUS;
    }
    return GO_TO_PREVIOUS;
}

static int load_bmarks(void* param)
{
    (void)param;
    if(bookmark_mrb_load())
        return GO_TO_WPS;
    return GO_TO_PREVIOUS;
}

/* These are all static const'd from apps/menus/ *.c
   so little hack so we can use them */
extern struct menu_item_ex
        file_menu,
#ifdef HAVE_TAGCACHE
        tagcache_menu,
#endif
        main_menu_,
        manage_settings,
        plugin_menu,
        playlist_options,
        info_menu,
        system_menu;
static const struct root_items items[] = {
    [GO_TO_FILEBROWSER] =   { browser, (void*)GO_TO_FILEBROWSER, &file_menu},
#ifdef HAVE_TAGCACHE
    [GO_TO_DBBROWSER] =     { browser, (void*)GO_TO_DBBROWSER, &tagcache_menu },
#endif
    [GO_TO_WPS] =           { wpsscrn, NULL, &playback_settings },
    [GO_TO_MAINMENU] =      { miscscrn, (struct menu_item_ex*)&main_menu_,
                                                            &manage_settings },

#ifdef HAVE_RECORDING
    [GO_TO_RECSCREEN] =     {  recscrn, NULL, &recording_settings_menu },
#endif

#if CONFIG_TUNER
    [GO_TO_FM] =            { radio, NULL, &radio_settings_menu },
#endif

    [GO_TO_RECENTBMARKS] =  { load_bmarks, NULL, &bookmark_settings_menu },
    [GO_TO_BROWSEPLUGINS] = { miscscrn, &plugin_menu, NULL },
    [GO_TO_PLAYLISTS_SCREEN] = { playlist_view_catalog, NULL,
                                                        &playlist_options },
    [GO_TO_PLAYLIST_VIEWER] = { playlist_view, NULL, &playlist_options },
    [GO_TO_SYSTEM_SCREEN] = { miscscrn, &info_menu, &system_menu },
    [GO_TO_SHORTCUTMENU] = { do_shortcut_menu, NULL, NULL },
#ifdef QUAVER
    [GO_TO_QUAVER_PODCASTS] = { podcasts_screen, NULL, NULL },
    [GO_TO_QUAVER_BRIEFING] = { briefing_screen, NULL, NULL },
    [GO_TO_QUAVER_KIDS] = { kids_screen, NULL, NULL },
#ifdef HAVE_TAGCACHE
    [GO_TO_QUAVER_KIDS_MUSIC] = { kids_music_screen, NULL, NULL },
#endif
    [GO_TO_QUAVER_SOUNDS] = { sounds_screen, NULL, NULL },
    [GO_TO_QUAVER_POMODORO] = { pomodoro_screen, NULL, NULL },
#endif

};
#define NUM_ITEMS (int)(sizeof(items)/sizeof(*items))

static int item_callback(int action,
                         const struct menu_item_ex *this_item,
                         struct gui_synclist *this_list);

MENUITEM_RETURNVALUE(shortcut_menu, ID2P(LANG_SHORTCUTS), GO_TO_SHORTCUTMENU,
                        NULL, Icon_Bookmark);

MENUITEM_RETURNVALUE(file_browser, ID2P(LANG_DIR_BROWSER), GO_TO_FILEBROWSER,
                        NULL, Icon_file_view_menu);
#ifdef HAVE_TAGCACHE
MENUITEM_RETURNVALUE(db_browser,
#ifdef QUAVER
                        QUAVER_MUSIC_NAME, /* quaver: Home = Player / Music / Podcasts / Settings */
#else
                        ID2P(LANG_TAGCACHE),
#endif
                        GO_TO_DBBROWSER, NULL, Icon_Audio);
#endif
MENUITEM_RETURNVALUE(rocks_browser, ID2P(LANG_PLUGINS), GO_TO_BROWSEPLUGINS,
                        NULL, Icon_Plugin);

static char *get_wps_item_name(int selected_item, void * data,
                               char *buffer, size_t buffer_len)
{
    (void)selected_item; (void)data; (void)buffer; (void)buffer_len;
#ifdef QUAVER
    return QUAVER_PLAYER_NAME; /* quaver: Home = Player / Music / Podcasts / Settings */
#endif
    if (audio_status())
        return ID2P(LANG_NOW_PLAYING);
    return ID2P(LANG_RESUME_PLAYBACK);
}
MENUITEM_RETURNVALUE_DYNTEXT(wps_item, GO_TO_WPS, NULL, get_wps_item_name,
                                NULL, NULL, Icon_Playback_menu);
#ifdef HAVE_RECORDING
MENUITEM_RETURNVALUE(rec, ID2P(LANG_RECORDING), GO_TO_RECSCREEN,
                        NULL, Icon_Recording);
#endif
#if CONFIG_TUNER
MENUITEM_RETURNVALUE(fm, ID2P(LANG_FM_RADIO), GO_TO_FM,
                        item_callback, Icon_Radio_screen);
#endif
MENUITEM_RETURNVALUE(menu_, ID2P(LANG_SETTINGS), GO_TO_MAINMENU,
                        NULL, Icon_Submenu_Entered);
#ifdef QUAVER
/* quaver (B1-T51): Podcasts on Home; Line's and Orbit's icon strips have a
 * broadcast mast at Icon_Radio_screen */
MENUITEM_RETURNVALUE(quaver_podcasts, QUAVER_PODCASTS_NAME,
                     GO_TO_QUAVER_PODCASTS, item_callback, Icon_Radio_screen);
/* quaver (DB-T14): Daily Briefing, hidden without one (item_callback). The
 * strips have a sun at Icon_Remote_Display_menu (DB-T16): no H2 has a
 * remote's screen. */
MENUITEM_RETURNVALUE(quaver_briefing, QUAVER_BRIEFING_NAME,
                     GO_TO_QUAVER_BRIEFING, item_callback,
                     Icon_Remote_Display_menu);
/* quaver (KM-T02): Kids Mode. Home's hidden part has Kids Mode above
 * Settings; while it's on, Home is Player, Music (the allowed music),
 * Podcasts (the allowed shows) and, hidden, Leave Kids Mode. */
/* the footprints (Icon_Preset), and the arrow back (Icon_Reverse_Cursor) */
MENUITEM_RETURNVALUE(kids_item, QUAVER_KIDS_NAME, GO_TO_QUAVER_KIDS,
                     NULL, Icon_Preset);
MENUITEM_RETURNVALUE(kids_leave_item, QUAVER_KIDS_LEAVE_NAME,
                     GO_TO_QUAVER_KIDS, NULL, Icon_Reverse_Cursor);
#ifdef HAVE_TAGCACHE
MENUITEM_RETURNVALUE(kids_music_item, QUAVER_MUSIC_NAME,
                     GO_TO_QUAVER_KIDS_MUSIC, item_callback, Icon_Audio);
#endif
/* quaver (SFS-T01): Sounds, hidden without any (item_callback); the strips'
 * waveform (Icon_EQ), Music has the note */
MENUITEM_RETURNVALUE(quaver_sounds, QUAVER_SOUNDS_NAME,
                     GO_TO_QUAVER_SOUNDS, item_callback, Icon_EQ);
/* quaver (PT-T02): Pomodoro, between Daily Briefing and Sounds; not on
 * the kids Home (kids_home[]). The strips' filled dot (Icon_Recording):
 * no H2 records. */
MENUITEM_RETURNVALUE(quaver_pomodoro, QUAVER_POMODORO_NAME,
                     GO_TO_QUAVER_POMODORO, NULL, Icon_Recording);
#endif
MENUITEM_RETURNVALUE(bookmarks, ID2P(LANG_BOOKMARK_MENU_RECENT_BOOKMARKS),
                        GO_TO_RECENTBMARKS,  item_callback,
                        Icon_Bookmark);
MENUITEM_RETURNVALUE(playlists, ID2P(LANG_PLAYLISTS), GO_TO_PLAYLISTS_SCREEN,
                     NULL, Icon_Playlist);
MENUITEM_RETURNVALUE(system_menu_, ID2P(LANG_SYSTEM), GO_TO_SYSTEM_SCREEN,
                     NULL, Icon_System_menu);
#if defined(CREATIVE_ZVx) && !defined(SIMULATOR)
/* clean shutdown ending in the PIC reset pulse (0x35), see
 * power-creativezvm.c: a plain restart into the boot process. */
static int zvm_reboot(void)
{
    extern bool zvm_reboot_requested;
    zvm_reboot_requested = true;
    sys_poweroff();
    return 0;
}
MENUITEM_FUNCTION(reboot_item, 0, "Reboot",
                  zvm_reboot, NULL, Icon_System_menu);
#endif

struct menu_item_ex root_menu_;
#ifdef QUAVER
/* quaver (KM-T02): the kids Home's items, in Home's places: the card,
 * Music, Podcasts and the hidden part */
static const struct menu_item_ex *kids_home[] = {
    &wps_item,
#ifdef HAVE_TAGCACHE
    &kids_music_item,
#endif
    &quaver_podcasts,
    &quaver_sounds,     /* SFS-T05: the allowed sounds, hidden without any */
    &kids_leave_item,
};
static const struct menu_item_ex **adult_home;
static int adult_home_flags;

/* Home's items for Kids Mode on or off, as Home opens: true if they
 * changed */
static bool quaver_home_items(void)
{
    bool kids = quaver_kids_active();
    bool shown = root_menu_.submenus == kids_home;
    if (kids == shown)
        return false;
    if (kids)
    {
        adult_home = root_menu_.submenus;
        adult_home_flags = root_menu_.flags;
        root_menu_.submenus = kids_home;
        root_menu_.flags = (adult_home_flags & ~(MENU_COUNT_MASK << MENU_COUNT_SHIFT))
                         | MENU_ITEM_COUNT(ARRAYLEN(kids_home));
    }
    else
    {
        root_menu_.submenus = adult_home;
        root_menu_.flags = adult_home_flags;
    }
    return true;
}
#endif
static struct menu_callback_with_desc root_menu_desc = {
        item_callback,
#ifdef QUAVER
        QUAVER_NAME, /* quaver: branding */
#else
        ID2P(LANG_ROCKBOX_TITLE),
#endif
        Icon_Rockbox };

static struct menu_table menu_table[] = {
    /* Order here represents the default ordering */
    { "bookmarks", &bookmarks },
    { "files", &file_browser },
#ifdef HAVE_TAGCACHE
    { "database", &db_browser },
#endif
    { "wps", &wps_item },
    { "settings", &menu_ },
#ifdef HAVE_RECORDING
    { "recording", &rec },
#endif
#if CONFIG_TUNER
    { "radio", &fm },
#endif
    { "playlists", &playlists },
    { "plugins", &rocks_browser },
    { "system_menu", &system_menu_ },
    { "shortcuts", &shortcut_menu },
#ifdef QUAVER
    { "podcasts", &quaver_podcasts }, /* quaver (B1-T51) */
    { "briefing", &quaver_briefing }, /* quaver (DB-T14) */
    { "kids", &kids_item }, /* quaver (KM-T02) */
    { "sounds", &quaver_sounds },     /* quaver (SFS-T01) */
    { "pomodoro", &quaver_pomodoro }, /* quaver (PT-T02) */
#endif
#if defined(CREATIVE_ZVx) && !defined(SIMULATOR)
    { "reboot", &reboot_item },
#endif
};
#define MAX_MENU_ITEMS (sizeof(menu_table) / sizeof(struct menu_table))
static struct menu_item_ex *root_menu__[MAX_MENU_ITEMS];

struct menu_table *root_menu_get_options(int *nb_options)
{
    *nb_options = MAX_MENU_ITEMS;

    return menu_table;
}

void root_menu_load_from_cfg(void* setting, char *value)
{
    char *next = value, *start, *end;
    unsigned int menu_item_count = 0, i;
    bool main_menu_added = false;

    if (*value == '-')
    {
        root_menu_set_default(setting, NULL);
        return;
    }
    root_menu_.flags = MENU_HAS_DESC | MT_MENU;
    root_menu_.submenus = (const struct menu_item_ex **)&root_menu__;
    root_menu_.callback_and_desc = &root_menu_desc;

    while (next && menu_item_count < MAX_MENU_ITEMS)
    {
        start = next;
        next = strchr(next, ',');
        if (next)
        {
            *next = '\0';
            next++;
        }
        start = skip_whitespace(start);
        if ((end = strchr(start, ' ')))
            *end = '\0';
        for (i=0; i<MAX_MENU_ITEMS; i++)
        {
            if (*start && !strcmp(start, menu_table[i].string))
            {
                root_menu__[menu_item_count++] = (struct menu_item_ex *)menu_table[i].item;
                if (menu_table[i].item == &menu_)
                    main_menu_added = true;
                break;
            }
        }
    }
    if (!main_menu_added)
        root_menu__[menu_item_count++] = (struct menu_item_ex *)&menu_;
    root_menu_.flags |= MENU_ITEM_COUNT(menu_item_count);
    *(bool*)setting = true;
}

char* root_menu_write_to_cfg(void* setting, char*buf, int buf_len)
{
    (void)setting;
    unsigned i, written, j;
    for (i = 0; i < MENU_GET_COUNT(root_menu_.flags); i++)
    {
        for (j=0; j<MAX_MENU_ITEMS; j++)
        {
            if (menu_table[j].item == root_menu__[i])
            {
                written = snprintf(buf, buf_len, "%s, ", menu_table[j].string);
                buf_len -= written;
                buf += written;
                break;
            }
        }
    }
    return buf;
}

void root_menu_set_default(void* setting, void* defaultval)
{
    unsigned i;
    (void)defaultval;

#ifdef QUAVER
    /* quaver: shorter default root menu, see QUAVER_ROOT_MENU */
    {
        char order[] = QUAVER_ROOT_MENU;
        (void)i;
        root_menu_load_from_cfg(setting, order);
        *(bool*)setting = false;
        return;
    }
#endif
    root_menu_.flags = MENU_HAS_DESC | MT_MENU;
    root_menu_.submenus = (const struct menu_item_ex **)&root_menu__;
    root_menu_.callback_and_desc = &root_menu_desc;

    for (i=0; i<MAX_MENU_ITEMS; i++)
    {
        root_menu__[i] = (struct menu_item_ex *)menu_table[i].item;
    }
    root_menu_.flags |= MENU_ITEM_COUNT(MAX_MENU_ITEMS);
    *(bool*)setting = false;
}

bool root_menu_is_changed(void* setting, void* defaultval)
{
    (void)defaultval;
    return *(bool*)setting;
}

static int item_callback(int action,
                         const struct menu_item_ex *this_item,
                         struct gui_synclist *this_list)
{
    (void)this_list;
    switch (action)
    {
        case ACTION_TREE_STOP:
            return ACTION_REDRAW;
        case ACTION_REQUEST_MENUITEM:
#if CONFIG_TUNER
            if (this_item == &fm)
            {
                if (radio_hardware_present() == 0)
                    return ACTION_EXIT_MENUITEM;
            }
            else
#endif
                if (this_item == &bookmarks)
            {
                if (global_settings.usemrb == 0)
                    return ACTION_EXIT_MENUITEM;
            }
#ifdef QUAVER
            /* quaver (DB-T14): only with a briefing on the card */
            if (this_item == &quaver_briefing && !quaver_briefing_available())
                return ACTION_EXIT_MENUITEM;
            /* quaver (KM-T02): the kids Home hides a row with nothing
             * allowed in it */
            if (this_item == &quaver_podcasts)
            {
                if (quaver_kids_active()
                    && quaver_kids_count(QUAVER_KIDS_PODCAST) == 0)
                    return ACTION_EXIT_MENUITEM;
            }
#ifdef HAVE_TAGCACHE
            else if (this_item == &kids_music_item)
            {
                if (quaver_kids_music_rows() == 0)
                    return ACTION_EXIT_MENUITEM;
            }
#endif
            /* quaver (SFS-T01): only with a sound on the card */
            if (this_item == &quaver_sounds && !quaver_sounds_available())
                return ACTION_EXIT_MENUITEM;
#endif
        break;
    }
    return action;
}

static int get_selection(int last_screen)
{
    int i;
    int len = ARRAYLEN(root_menu__);
    const struct menu_item_ex **home =
        (const struct menu_item_ex **)root_menu__;
#ifdef QUAVER
    /* quaver: Home fills only some of the slots; the rest are NULL, and
     * BACK to Home from a screen that isn't on it (Files, Plugins, the
     * Playlists screen) looked at them */
    len = MENU_GET_COUNT(root_menu_.flags);
    /* (KM-T02): Kids Mode's Home, or the usual one */
    home = (const struct menu_item_ex **)root_menu_.submenus;
#endif
    for(i=0; i < len; i++)
    {
        if (((home[i]->flags&MENU_TYPE_MASK) == MT_RETURN_VALUE) &&
            (home[i]->value == last_screen))
        {
            return i;
        }
    }
    return 0;
}

static inline int load_screen(int screen)
{
    /* set the global_status.last_screen before entering,
        if we dont we will always return to the wrong screen on boot */
    int old_previous = last_screen;
    int ret_val;
    enum current_activity activity = ACTIVITY_UNKNOWN;
    if (screen <= GO_TO_ROOT)
        return screen;
    if (screen == old_previous)
        old_previous = GO_TO_ROOT;
#ifdef QUAVER
    if (screen == GO_TO_WPS && last_screen != GO_TO_WPS)
        wps_from = last_screen;
#endif
    global_status.last_screen = (char)screen;
    status_save(false);

    if (screen == GO_TO_BROWSEPLUGINS)
        activity = ACTIVITY_PLUGINBROWSER;
    else if (screen == GO_TO_MAINMENU)
        activity = ACTIVITY_SETTINGS;
    else if (screen == GO_TO_SYSTEM_SCREEN)
        activity =  ACTIVITY_SYSTEMSCREEN;

    if (activity != ACTIVITY_UNKNOWN)
        push_current_activity(activity);

    ret_val = items[screen].function(items[screen].param);

    if (activity != ACTIVITY_UNKNOWN)
    {
        if (ret_val == GO_TO_PLUGIN
            || ret_val == GO_TO_WPS
            || ret_val == GO_TO_PREVIOUS_MUSIC
            || ret_val == GO_TO_PREVIOUS_BROWSER
            || ret_val == GO_TO_FILEBROWSER)
        {
            pop_current_activity_without_refresh();
        }
        else
            pop_current_activity();
    }

    last_screen = screen;
    if (ret_val == GO_TO_PREVIOUS)
        last_screen = old_previous;
    return ret_val;
}

#ifdef QUAVER
/* quaver: Settings > Advanced opens Files, Plugins, Recent Bookmarks and
 * System in place, inside the Settings menu, so BACK at their top returns
 * there with the item still selected. What they open (Now Playing, a
 * plugin) still goes to the root menu. */
/* A plugin chosen in one of them: run it here, as load_plugin_screen()
 * does for the root menu (which it can't be used for: it moves the root
 * menu's history). false: open the screen again afterwards. */
static bool quaver_run_plugin(int *ret)
{
    int loops = 100;
    int pret;
    do
    {
        open_plugin_load_entry(ID2P(LANG_OPEN_PLUGIN));
        struct open_plugin_entry_t *op_entry = open_plugin_get_entry();
        char *path = op_entry->path;
        char *param = op_entry->param[0] ? op_entry->param : NULL;
        if (path[0] == '\0')
            return (*ret = 0), true;
        pret = plugin_load(path, param);
    } while (pret == PLUGIN_GOTO_PLUGIN && loops-- > 0);

    switch (pret)
    {
        case PLUGIN_GOTO_WPS:
            *ret = GO_TO_WPS;
            return true;
        case PLUGIN_USB_CONNECTED:
            *ret = MENU_ATTACHED_USB;
            return true;
        case PLUGIN_GOTO_ROOT:
            *ret = GO_TO_ROOT;
            return true;
    }
    return false;
}

int quaver_open_root_screen(int screen)
{
    enum current_activity activity = ACTIVITY_UNKNOWN;
    int ret;

    if (screen == GO_TO_BROWSEPLUGINS)
        activity = ACTIVITY_PLUGINBROWSER;
    else if (screen == GO_TO_SYSTEM_SCREEN)
        activity = ACTIVITY_SYSTEMSCREEN;

    while (true)
    {
        if (activity != ACTIVITY_UNKNOWN)
            push_current_activity(activity);

        ret = items[screen].function(items[screen].param);

        if (activity != ACTIVITY_UNKNOWN)
        {
            if (ret == GO_TO_PLUGIN || ret == GO_TO_WPS ||
                ret == GO_TO_PREVIOUS_MUSIC || ret == GO_TO_PREVIOUS_BROWSER ||
                ret == GO_TO_FILEBROWSER)
                pop_current_activity_without_refresh();
            else
                pop_current_activity();
        }

        if (ret != GO_TO_PLUGIN || quaver_run_plugin(&ret))
            break;
        /* the plugin ended: back to the screen it was chosen in */
    }

    if (ret == GO_TO_ROOT || ret == GO_TO_PREVIOUS) /* BACK at the top */
        return 0;                                  /* stay in Advanced */
    return ret;
}
#endif

static int load_context_screen(int selection)
{
    const struct menu_item_ex *context_menu = NULL;
    int retval = GO_TO_PREVIOUS;
    push_current_activity(ACTIVITY_CONTEXTMENU);
    if ((root_menu__[selection]->flags&MENU_TYPE_MASK) == MT_RETURN_VALUE)
    {
        int item = root_menu__[selection]->value;
        context_menu = items[item].context_menu;
    }
    /* special cases */
    else if (root_menu__[selection] == &info_menu)
    {
        context_menu = &system_menu;
    }

    if (context_menu)
        retval = do_menu(context_menu, NULL, NULL, false);
    pop_current_activity();
    return retval;
}

static int load_plugin_screen(char *key)
{
    int ret_val = PLUGIN_ERROR;
    int loops = 100;
    int old_previous = last_screen;
    int old_global = global_status.last_screen;
    last_screen = next_screen;
    global_status.last_screen = (char)next_screen;

    while(loops-- > 0) /* just to keep things from getting out of hand */
    {
        int opret = open_plugin_load_entry(key);
        struct open_plugin_entry_t *op_entry = open_plugin_get_entry();
        char *path = op_entry->path;
        char *param = op_entry->param;
        if (param[0] == '\0')
            param = NULL;
        if (path[0] == '\0' && key)
            path = P2STR((unsigned char *)key);
        int ret = plugin_load(path, param);

        if (ret == PLUGIN_USB_CONNECTED || ret == PLUGIN_ERROR)
            ret_val = GO_TO_ROOT;
        else if (ret == PLUGIN_GOTO_WPS) /* prevent infinite loop */
            ret_val = old_global == GO_TO_WPS ? GO_TO_BROWSEPLUGINS : GO_TO_WPS;
        else if (ret == PLUGIN_GOTO_PLUGIN)
        {
            if(op_entry->lang_id == LANG_OPEN_PLUGIN)
            {
                if (key == (char*)ID2P(LANG_SHORTCUTS))
                {
                    op_entry->lang_id = LANG_SHORTCUTS;
                }
                else /* Bugfix ensure proper key */
                {
                    key = ID2P(LANG_OPEN_PLUGIN);
                }
            }
            continue;
        }
        else
        {
            if (ret == PLUGIN_GOTO_ROOT)
                ret_val = GO_TO_ROOT;
            else
                ret_val = GO_TO_PREVIOUS;
            /* Prevents infinite loop with WPS, Plugins, Previous Screen*/
            if (ret == PLUGIN_OK && old_global == GO_TO_WPS && !audio_status())
                ret_val = GO_TO_ROOT;
            last_screen = (old_previous == next_screen || old_global == GO_TO_ROOT)
                ? GO_TO_ROOT : old_previous;
            if (last_screen == GO_TO_ROOT)
                global_status.last_screen = GO_TO_ROOT;
        }
        /* ret_val != GO_TO_PLUGIN */

        if (opret != OPEN_PLUGIN_NEEDS_FLUSHED || last_screen != GO_TO_WPS)
        {
            /* Keep the entry in case of GO_TO_PREVIOUS */
            op_entry->hash = 0; /*remove hash -- prevents flush to disk */
            op_entry->lang_id = LANG_PREVIOUS_SCREEN;
            /*open_plugin_add_path(NULL, NULL, NULL);// clear entry */
        }
        break;
    } /*while */
    return ret_val;
}

static void ignore_back_button_stub(bool ignore)
{
#if (CONFIG_PLATFORM&PLATFORM_ANDROID)
    /* BACK button to be handled by Android instead of rockbox */
    android_ignore_back_button(ignore);
#else
    (void) ignore;
#endif
}

static int root_menu_setup_screens(void)
{
    int new_screen = next_screen;
    if (global_settings.start_in_screen == 0)
        new_screen = global_status.last_screen;
    else
        new_screen = global_settings.start_in_screen - 2;

    if (new_screen >= NUM_ITEMS ||
        (new_screen == GO_TO_WPS && global_status.resume_index == -1))
        new_screen = GO_TO_ROOT;
    else if (new_screen == GO_TO_PLUGIN)
    {
        if (global_status.last_screen == GO_TO_SHORTCUTMENU)
        {
            /* Can make this any value other than GO_TO_SHORTCUTMENU
               otherwise it takes over on startup when the user wanted
               the plugin at key - LANG_START_SCREEN */
            global_status.last_screen = GO_TO_PLUGIN;
        }
        if(global_status.last_screen == GO_TO_SHORTCUTMENU ||
           global_status.last_screen == GO_TO_PLUGIN)
        {
            if (global_settings.start_in_screen == 0)
            {  /* Start in: Previous Screen */
                last_screen = GO_TO_PREVIOUS;
                global_status.last_screen = GO_TO_ROOT;
                /* since the plugin has GO_TO_PLUGIN as origin it
                   will just return GO_TO_PREVIOUS <=> GO_TO_PLUGIN in a loop
                   To allow exit after restart we check for GO_TO_ROOT
                   if so exit to ROOT after the plugin exits */
            }
        }
    }
#if CONFIG_TUNER
    add_event(PLAYBACK_EVENT_START_PLAYBACK, rootmenu_start_playback_callback);
#endif
    add_event(PLAYBACK_EVENT_TRACK_CHANGE, rootmenu_track_changed_callback);
#ifdef HAVE_RTC_ALARM
    int alarm_wake_up_screen = 0;
    if ( rtc_check_alarm_started(true) )
    {
        rtc_enable_alarm(false);

#if (defined(HAVE_RECORDING) || CONFIG_TUNER)
        alarm_wake_up_screen = global_settings.alarm_wake_up_screen;
#endif
        switch (alarm_wake_up_screen)
        {
#if CONFIG_TUNER
            case ALARM_START_FM:
                new_screen = GO_TO_FM;
                break;
#endif
#ifdef HAVE_RECORDING
            case ALARM_START_REC:
                recording_start_automatic = true;
                new_screen = GO_TO_RECSCREEN;
                break;
#endif
            default:
                new_screen = GO_TO_WPS;
                break;
        } /* switch() */
    }
#endif /* HAVE_RTC_ALARM */

#if defined(HAVE_HEADPHONE_DETECTION) || defined(HAVE_LINEOUT_DETECTION)
    if (new_screen == GO_TO_WPS && global_settings.unplug_autoresume)
    {
       new_screen = GO_TO_ROOT;
#ifdef HAVE_HEADPHONE_DETECTION
        if (headphones_inserted())
            new_screen = GO_TO_WPS;
#endif
#ifdef HAVE_LINEOUT_DETECTION
        if (lineout_inserted())
            new_screen = GO_TO_WPS;
#endif
    }
#endif /*(HAVE_HEADPHONE_DETECTION) || (HAVE_LINEOUT_DETECTION)*/
    return new_screen;
}


void root_menu(void)
{
    int previous_browser = global_status.last_browser;
    int selected = 0;
    int shortcut_origin = GO_TO_ROOT;

    push_current_activity(ACTIVITY_MAINMENU);
    next_screen = root_menu_setup_screens();

    while (true)
    {
        switch (next_screen)
        {
            case MENU_ATTACHED_USB:
            case MENU_SELECTED_EXIT:
                /* fall through */
            case GO_TO_ROOT:
#ifdef QUAVER
                /* quaver (KM-T02): Kids Mode on or off: its Home, from
                 * the top */
                if (quaver_home_items())
                    selected = 0;
                else
#endif
                if (last_screen != GO_TO_ROOT)
                    selected = get_selection(last_screen);
                global_status.last_screen = GO_TO_ROOT; /* We've returned to ROOT */
                /* When we are in the main menu we want the hardware BACK
                 * button to be handled by HOST instead of rockbox */
                ignore_back_button_stub(true);
#ifdef QUAVER
                quaver_home_open(true); /* quaver (B1-T35): Home opens */
#endif

                next_screen = do_menu(&root_menu_, &selected, NULL, false);

                ignore_back_button_stub(false);
#ifdef QUAVER
                quaver_home_open(false); /* quaver (B1-T35): and closes */
#endif
#ifdef QUAVER
                /* quaver: hold MENU (ACTION_STD_MENU) is Home everywhere,
                 * so at Home it stays here instead of going back (USA-T10);
                 * BACK at Home already does nothing */
                if (next_screen == GO_TO_PREVIOUS)
                    next_screen = GO_TO_ROOT;
#endif

                if (next_screen != GO_TO_PREVIOUS)
                    last_screen = GO_TO_ROOT;
                break;
#ifdef HAVE_TAGCACHE
            case GO_TO_DBBROWSER:
#endif
            case GO_TO_FILEBROWSER:
            case GO_TO_PLAYLISTS_SCREEN:
                global_status.last_browser = previous_browser = next_screen;
                goto load_next_screen;
                break;
#if CONFIG_TUNER
            case GO_TO_WPS:
            case GO_TO_FM:
                previous_music = next_screen;
                goto load_next_screen;
                break;
#endif /* With !CONFIG_TUNER previous_music is always GO_TO_WPS */

            case GO_TO_PREVIOUS:
            {
                next_screen = last_screen;
                if (last_screen == GO_TO_PLUGIN)/* for WPS */
                    last_screen = GO_TO_PREVIOUS;
                else if (last_screen == GO_TO_PREVIOUS)
                    next_screen = GO_TO_ROOT;
                break;
            }

            case GO_TO_PREVIOUS_BROWSER:
                next_screen = previous_browser;
#ifdef QUAVER
                /* quaver: BACK on Now Playing returns to the screen it
                 * was opened from, not the last browser used */
                if (last_screen == GO_TO_WPS)
                {
                    switch (wps_from)
                    {
                        case GO_TO_ROOT:
#ifdef HAVE_TAGCACHE
                        case GO_TO_DBBROWSER:
#endif
                        case GO_TO_FILEBROWSER:
                        case GO_TO_PLAYLISTS_SCREEN:
                        case GO_TO_MAINMENU:
                        case GO_TO_BROWSEPLUGINS:
                        case GO_TO_SYSTEM_SCREEN:
                        case GO_TO_RECENTBMARKS:
                        case GO_TO_SHORTCUTMENU:
                        case GO_TO_QUAVER_PODCASTS: /* quaver (B1-T51) */
#ifdef HAVE_TAGCACHE
                        case GO_TO_QUAVER_KIDS_MUSIC: /* quaver (KM-T02) */
#endif
                        case GO_TO_QUAVER_SOUNDS:   /* quaver (SFS-T01) */
                        case GO_TO_QUAVER_POMODORO: /* quaver (SFS-T12) */
                        case GO_TO_QUAVER_KIDS:     /* quaver (SFS-T12) */
                            next_screen = wps_from;
                            break;
                        case GO_TO_QUAVER_BRIEFING:
                            /* quaver (DB-T14): no list to go back to:
                             * Home, on Daily Briefing */
                            next_screen = GO_TO_ROOT;
                            last_screen = GO_TO_QUAVER_BRIEFING;
                            break;
                    }
                }
#endif
                break;

            case GO_TO_PREVIOUS_MUSIC:
                next_screen = previous_music;
                break;
            case GO_TO_ROOTITEM_CONTEXT:
                next_screen = load_context_screen(selected);
                break;
            case GO_TO_PLUGIN:
            {

                char *key;
                if (global_status.last_screen == GO_TO_SHORTCUTMENU)
                {
                    struct open_plugin_entry_t *op_entry = open_plugin_get_entry();
                    if (op_entry->lang_id == LANG_OPEN_PLUGIN)
                        op_entry->lang_id = LANG_SHORTCUTS;
                    shortcut_origin = last_screen;
                    key = ID2P(LANG_SHORTCUTS);
                }
                else
                {
                    switch (last_screen)
                    {
                        case GO_TO_ROOT:
                            key = ID2P(LANG_START_SCREEN);
                            break;
                        case GO_TO_WPS:
                            key = ID2P(LANG_ONPLAY_MENU_TITLE);
                            break;
                        case GO_TO_SHORTCUTMENU:
                            key = ID2P(LANG_SHORTCUTS);
                            break;
                        case GO_TO_PREVIOUS:
                            key = ID2P(LANG_PREVIOUS_SCREEN);
                            break;
                        default:
                            key = ID2P(LANG_OPEN_PLUGIN);
                            break;
                    }
                }

                next_screen = load_plugin_screen(key);

                if (next_screen == GO_TO_PREVIOUS)
                {
                    /* shortcuts may take several trips through the GO_TO_PLUGIN
                       case make sure we preserve and restore the origin */
                    if(tree_get_context()->out_of_tree > 0) /* a shortcut has been selected */
                    {
                        next_screen = GO_TO_FILEBROWSER;
                        shortcut_origin = GO_TO_ROOT;
                        /* note in some cases there is a screen to return to
                        but the history is rewritten as if you browsed here
                        from the root so return there when finished */
                    }
                    else if (shortcut_origin != GO_TO_ROOT)
                    {
                        if (shortcut_origin != GO_TO_WPS)
                            next_screen = shortcut_origin;
                        shortcut_origin = GO_TO_ROOT;
                    }
                    /* skip GO_TO_PREVIOUS */
                    if (last_screen == GO_TO_BROWSEPLUGINS)
                    {
                        next_screen = last_screen;
                        last_screen = GO_TO_PLUGIN;
                    }
                }
                previous_browser = (next_screen == GO_TO_WPS) ?
                                   GO_TO_PLUGIN : global_status.last_browser;
                break;
            }
            default:
                goto load_next_screen;
                break;
        } /* switch() */
        continue;
load_next_screen: /* load_screen is inlined */
        next_screen = load_screen(next_screen);
    }

}
