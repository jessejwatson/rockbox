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
#include "sound.h"
#include "lang.h"
#include "action.h"
#include "settings.h"
#include "menu.h"
#include "sound_menu.h"
#include "eq_menu.h"
#include "exported_menus.h"
#include "menu_common.h"
#include "splash.h"
#include "kernel.h"
#include "talk.h"
#include "option_select.h"
#include "misc.h"
#ifdef QUAVER
#include "quaver.h" /* quaver: Settings menus (USA-T02) */
#include "playback.h"
#endif

static const char* vol_limit_format(char* buffer, size_t buffer_size, int value,
                      const char* unit)
{
    (void)unit;
    format_sound_value(buffer, buffer_size, SOUND_VOLUME, value);
    return buffer;
}

/* quaver: the screen split out of volume_limit_callback, so Settings >
   Sound can open it under its own title; upstream's behaviour is the same */
static void volume_limit_screen(const unsigned char *title)
{
    static struct int_setting volume_limit_int_setting;

    volume_limit_int_setting = (struct int_setting)
    {
        .option_callback = NULL,
        .unit = UNIT_DB,
        .step = sound_steps(SOUND_VOLUME),
        .min = sound_min(SOUND_VOLUME),
        .max = sound_max(SOUND_VOLUME),
        .formatter = vol_limit_format,
        .get_talk_id = NULL
    };

    struct settings_list setting;
    setting.flags = F_BANFROMQS|F_INT_SETTING|F_T_INT|F_NO_WRAP;
    setting.lang_id = LANG_VOLUME_LIMIT;
    setting.default_val.int_ = volume_limit_int_setting.max;
    setting.int_setting = &volume_limit_int_setting;
    setting.setting = &global_settings.volume_limit;
    option_screen(&setting, NULL, false, (unsigned char *)title);
}

static int volume_limit_callback(int action,
                                 const struct menu_item_ex *this_item,
                                 struct gui_synclist *this_list)
{
    (void)this_item;
    (void)this_list;

    switch (action)
    {
        case ACTION_ENTER_MENUITEM:
            volume_limit_screen(ID2P(LANG_VOLUME_LIMIT));
            /* Fallthrough */
        case ACTION_EXIT_MENUITEM: /* on exit */
            setvol();
            break;
    }
    return action;
}

/***********************************/
/*    SOUND MENU                   */
MENUITEM_SETTING(volume, &global_status.volume, NULL);
MENUITEM_SETTING(volume_limit, &global_settings.volume_limit, volume_limit_callback);
#ifdef AUDIOHW_HAVE_BASS
MENUITEM_SETTING(bass, &global_settings.bass,
#ifdef HAVE_SW_TONE_CONTROLS
    lowlatency_callback
#else
    NULL
#endif
);

#ifdef AUDIOHW_HAVE_BASS_CUTOFF
MENUITEM_SETTING(bass_cutoff, &global_settings.bass_cutoff, NULL);
#endif
#endif /* AUDIOHW_HAVE_BASS */


#ifdef AUDIOHW_HAVE_TREBLE
MENUITEM_SETTING(treble, &global_settings.treble,
#ifdef HAVE_SW_TONE_CONTROLS
    lowlatency_callback
#else
    NULL
#endif
);

#ifdef AUDIOHW_HAVE_TREBLE_CUTOFF
MENUITEM_SETTING(treble_cutoff, &global_settings.treble_cutoff, NULL);
#endif
#endif /* AUDIOHW_HAVE_TREBLE */


MENUITEM_SETTING(balance, &global_settings.balance, NULL);
MENUITEM_SETTING(channel_config, &global_settings.channel_config,
    lowlatency_callback
);
MENUITEM_SETTING(stereo_width, &global_settings.stereo_width,
    lowlatency_callback
);

#ifdef AUDIOHW_HAVE_DEPTH_3D
MENUITEM_SETTING(depth_3d, &global_settings.depth_3d, NULL);
#endif

#ifdef AUDIOHW_HAVE_FILTER_ROLL_OFF
MENUITEM_SETTING(roll_off, &global_settings.roll_off, NULL);
#endif

#ifdef HAVE_EROS_QN_CODEC
MENUITEM_SETTING(hp_lo_select, &global_settings.hp_lo_select,NULL);
#endif

#ifdef AUDIOHW_HAVE_POWER_MODE
MENUITEM_SETTING(power_mode, &global_settings.power_mode, NULL);
#endif

    /* Crossfeed Submenu */
    MENUITEM_SETTING(crossfeed, &global_settings.crossfeed, lowlatency_callback);
    MENUITEM_SETTING(crossfeed_direct_gain,
                     &global_settings.crossfeed_direct_gain, lowlatency_callback);
    MENUITEM_SETTING(crossfeed_cross_gain,
                     &global_settings.crossfeed_cross_gain, lowlatency_callback);
    MENUITEM_SETTING(crossfeed_hf_attenuation,
                     &global_settings.crossfeed_hf_attenuation, lowlatency_callback);
    MENUITEM_SETTING(crossfeed_hf_cutoff,
                     &global_settings.crossfeed_hf_cutoff, lowlatency_callback);
    MAKE_MENU(crossfeed_menu,ID2P(LANG_CROSSFEED), NULL, Icon_NOICON,
              &crossfeed, &crossfeed_direct_gain, &crossfeed_cross_gain,
              &crossfeed_hf_attenuation, &crossfeed_hf_cutoff);

#ifdef HAVE_PITCHCONTROL
static int timestretch_callback(int action,
                                const struct menu_item_ex *this_item,
                                struct gui_synclist *this_list)
{
    (void)this_list;
    switch (action)
    {
        case ACTION_EXIT_MENUITEM: /* on exit */
            if (global_settings.timestretch_enabled && !dsp_timestretch_available())
                splash(HZ*2, ID2P(LANG_PLEASE_REBOOT));
            break;
    }
    lowlatency_callback(action, this_item, NULL);
    return action;
}
    MENUITEM_SETTING(timestretch_enabled,
                     &global_settings.timestretch_enabled, timestretch_callback);
#endif

    MENUITEM_SETTING(dithering_enabled,
                     &global_settings.dithering_enabled, lowlatency_callback);
    MENUITEM_SETTING(afr_enabled,
                     &global_settings.afr_enabled, lowlatency_callback);
    MENUITEM_SETTING(pbe,
                     &global_settings.pbe, lowlatency_callback);
    MENUITEM_SETTING(pbe_precut,
                     &global_settings.pbe_precut, lowlatency_callback);
    MAKE_MENU(pbe_menu,ID2P(LANG_PBE), NULL, Icon_NOICON,
              &pbe,&pbe_precut);
    MENUITEM_SETTING(surround_enabled,
                     &global_settings.surround_enabled, lowlatency_callback);
    MENUITEM_SETTING(surround_balance,
                     &global_settings.surround_balance, lowlatency_callback);
    MENUITEM_SETTING(surround_fx1,
                     &global_settings.surround_fx1, lowlatency_callback);
    MENUITEM_SETTING(surround_fx2,
                     &global_settings.surround_fx2, lowlatency_callback);
    MENUITEM_SETTING(surround_method2,
                     &global_settings.surround_method2, lowlatency_callback);
    MENUITEM_SETTING(surround_mix,
                     &global_settings.surround_mix, lowlatency_callback);
    MAKE_MENU(surround_menu,ID2P(LANG_SURROUND), NULL, Icon_NOICON,
              &surround_enabled,&surround_balance,&surround_fx1,&surround_fx2,&surround_method2,&surround_mix);

    /* compressor submenu */
    MENUITEM_SETTING(compressor_threshold,
                     &global_settings.compressor_settings.threshold,
                     lowlatency_callback);
    MENUITEM_SETTING(compressor_gain,
                     &global_settings.compressor_settings.makeup_gain,
                     lowlatency_callback);
    MENUITEM_SETTING(compressor_ratio,
                     &global_settings.compressor_settings.ratio,
                     lowlatency_callback);
    MENUITEM_SETTING(compressor_knee,
                     &global_settings.compressor_settings.knee,
                     lowlatency_callback);
    MENUITEM_SETTING(compressor_attack,
                     &global_settings.compressor_settings.attack_time,
                     lowlatency_callback);
    MENUITEM_SETTING(compressor_release,
                     &global_settings.compressor_settings.release_time,
                     lowlatency_callback);
    MAKE_MENU(compressor_menu,ID2P(LANG_COMPRESSOR), NULL, Icon_NOICON,
              &compressor_threshold, &compressor_gain, &compressor_ratio,
              &compressor_knee, &compressor_attack, &compressor_release);

#ifdef HAVE_SPEAKER
    MENUITEM_SETTING(speaker_mode, &global_settings.speaker_mode, NULL);
#endif

#ifdef AUDIOHW_HAVE_EQ
#endif /* AUDIOHW_HAVE_EQ */

MAKE_MENU(sound_settings, ID2P(LANG_SOUND_SETTINGS), NULL, Icon_Audio,
          &volume
          ,&volume_limit
#ifdef AUDIOHW_HAVE_BASS
          ,&bass
#endif
#ifdef AUDIOHW_HAVE_BASS_CUTOFF
          ,&bass_cutoff
#endif
#ifdef AUDIOHW_HAVE_TREBLE
          ,&treble
#endif
#ifdef AUDIOHW_HAVE_TREBLE_CUTOFF
          ,&treble_cutoff
#endif
#ifdef AUDIOHW_HAVE_EQ
          ,&audiohw_eq_tone_controls
#endif
          ,&balance,&channel_config,&stereo_width
#ifdef AUDIOHW_HAVE_DEPTH_3D
          ,&depth_3d
#endif
#ifdef AUDIOHW_HAVE_FILTER_ROLL_OFF
          ,&roll_off
#endif
#ifdef HAVE_EROS_QN_CODEC
          ,&hp_lo_select
#endif
#ifdef AUDIOHW_HAVE_POWER_MODE
          ,&power_mode
#endif
          ,&crossfeed_menu, &equalizer_menu, &dithering_enabled
          ,&surround_menu, &pbe_menu, &afr_enabled
#ifdef HAVE_PITCHCONTROL
          ,&timestretch_enabled
#endif
          ,&compressor_menu
#ifdef HAVE_SPEAKER
         ,&speaker_mode
#endif
         );

#ifdef QUAVER
/***********************************/
/* quaver: Settings > Sound (USA-T02): the stock settings an average
 * listener needs, with friendlier names. Everything else stays in
 * Settings > Advanced > Sound Settings, unchanged. */

/* EQ presets as band gains in tenths of a dB, on the equalizer's ten bands
 * (32 Hz ... 16 kHz, the user's cutoffs and Q are kept), and a precut that
 * stops the boosted bands from clipping. Flat turns the equalizer off. */
static const short quaver_eq_gains[QUAVER_EQ_CUSTOM][EQ_NUM_BANDS] = {
    [QUAVER_EQ_FLAT]   = {   0,   0,   0,   0,  0,  0,  0,  0,  0,   0 },
    [QUAVER_EQ_BASS]   = {  60,  50,  35,  15,  0,  0,  0,  0,  0,   0 },
    [QUAVER_EQ_TREBLE] = {   0,   0,   0,   0,  0, 10, 25, 40, 50,  60 },
    [QUAVER_EQ_VOCAL]  = { -20, -20, -10,   0, 20, 30, 30, 20,  0, -10 },
};
static const short quaver_eq_precut[QUAVER_EQ_CUSTOM] = { 0, 60, 60, 30 };

static int quaver_eq_preset(void)
{
    static const struct opt_items names[QUAVER_EQ_COUNT] = {
        { STR(LANG_QUAVER_EQ_FLAT) }, { STR(LANG_BASS) }, { STR(LANG_TREBLE) },
        { STR(LANG_QUAVER_EQ_VOCAL) }, { STR(LANG_QUAVER_EQ_CUSTOM) },
    };
    int preset = global_settings.quaver_eq_preset;
    if (preset < 0 || preset >= QUAVER_EQ_COUNT)
        preset = QUAVER_EQ_FLAT;
    int old = preset;

    if (set_option(str(LANG_QUAVER_EQ_PRESET), &preset, RB_INT,
                   names, QUAVER_EQ_COUNT, NULL))
        return MENU_ATTACHED_USB;

    if (preset != QUAVER_EQ_CUSTOM)
    {
        if (preset != old)
        {
            for (int i = 0; i < EQ_NUM_BANDS; i++)
                global_settings.eq_band_settings[i].gain = quaver_eq_gains[preset][i];
            global_settings.eq_precut = quaver_eq_precut[preset];
            global_settings.eq_enabled = preset != QUAVER_EQ_FLAT;
            global_settings.quaver_eq_preset = preset;
            eq_enabled_option_callback(global_settings.eq_enabled); /* applies */
            settings_save();
        }
        return 0;
    }

    /* Custom: the equalizer on, as it is, and the stock equalizer menu */
    global_settings.quaver_eq_preset = QUAVER_EQ_CUSTOM;
    global_settings.eq_enabled = true;
    eq_enabled_option_callback(true);
    settings_save();
    return do_menu(&equalizer_menu, NULL, NULL, false) == MENU_ATTACHED_USB ?
        MENU_ATTACHED_USB : 0;
}
MENUITEM_FUNCTION(quaver_eq_preset_item, MENU_FUNC_CHECK_RETVAL,
                  ID2P(LANG_QUAVER_EQ_PRESET), quaver_eq_preset, NULL, Icon_EQ);

/* stock settings under plainer names (see quaver_setting_screen); each
   applies the way its stock menu item does on exit */
static int quaver_volume_limit_screen(void)
{
    volume_limit_screen(ID2P(LANG_QUAVER_VOLUME_LIMIT));
    setvol();
    return 0;
}
MENUITEM_FUNCTION(quaver_volume_limit, 0, ID2P(LANG_QUAVER_VOLUME_LIMIT),
                  quaver_volume_limit_screen, NULL, Icon_NOICON);
static const struct quaver_named_setting quaver_replaygain_setting =
    { &global_settings.replaygain_settings.type, LANG_QUAVER_REPLAYGAIN,
      replaygain_update };
MENUITEM_FUNCTION_W_PARAM(quaver_replaygain, 0, ID2P(LANG_QUAVER_REPLAYGAIN),
                          quaver_setting_screen, (void*)&quaver_replaygain_setting,
                          NULL, Icon_NOICON);
#ifdef HAVE_CROSSFADE
static void quaver_crossfade_apply(void)
{
    audio_set_crossfade(global_settings.crossfade);
}
static const struct quaver_named_setting quaver_crossfade_setting =
    { &global_settings.crossfade, LANG_QUAVER_CROSSFADE, quaver_crossfade_apply };
MENUITEM_FUNCTION_W_PARAM(quaver_crossfade, 0, ID2P(LANG_QUAVER_CROSSFADE),
                          quaver_setting_screen, (void*)&quaver_crossfade_setting,
                          NULL, Icon_NOICON);
#endif

MAKE_MENU(quaver_sound_menu, ID2P(LANG_QUAVER_SOUND), NULL, Icon_Audio,
          &quaver_volume_limit, &quaver_eq_preset_item, &balance, &quaver_replaygain
#ifdef HAVE_CROSSFADE
          , &quaver_crossfade
#endif
          );
#endif /* QUAVER */
