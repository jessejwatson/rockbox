/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Copyright (C) 2010 Robert Bieber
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
#include "tag_table.h"

#define BAR_PARAMS "?[iP][iP][iP][iP]|s*"
/* The tag definition table */
static const struct tag_info legal_tags[] =
{
    /*{type,namelen+1,name\0param,flags}*/
#define TAG(type,name,param,flag) {(type),sizeof(name),(name "\0" param),(flag)}

    TAG(SKIN_TOKEN_ALIGN_CENTER,          "ac", "", 0),
    TAG(SKIN_TOKEN_ALIGN_LEFT,            "al", "", 0),
    TAG(SKIN_TOKEN_ALIGN_LEFT_RTL,        "aL", "", 0),
    TAG(SKIN_TOKEN_ALIGN_RIGHT,           "ar", "", 0),
    TAG(SKIN_TOKEN_ALIGN_RIGHT_RTL,       "aR", "", 0),
    TAG(SKIN_TOKEN_ALIGN_LANGDIRECTION,   "ax", "", 0),

    TAG(SKIN_TOKEN_LOGICAL_IF,            "if", "TS[ITS]|D", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_LOGICAL_AND,           "and", "T*", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_LOGICAL_OR,            "or", "T*", SKIN_REFRESH_DYNAMIC),

    TAG(SKIN_TOKEN_FILE_BITRATE,          "fb", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_FILE_CODEC,            "fc", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_FILE_FREQUENCY,        "ff", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_FILE_FREQUENCY_KHZ,    "fk", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_FILE_NAME_WITH_EXTENSION,  "fm", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_FILE_NAME,             "fn", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_FILE_PATH,             "fp", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_FILE_SIZE,             "fs", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_FILE_VBR,              "fv", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_FILE_DIRECTORY,        "d"  , "I", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_FILE_TEXT,             "ft" , "F|[is]", SKIN_REFRESH_STATIC),

    TAG(SKIN_TOKEN_FILE_BITRATE,          "Fb", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_FILE_CODEC,            "Fc", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_FILE_FREQUENCY,        "Ff", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_FILE_FREQUENCY_KHZ,    "Fk", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_FILE_NAME_WITH_EXTENSION,  "Fm", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_FILE_NAME,             "Fn", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_FILE_PATH,             "Fp", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_FILE_SIZE,             "Fs", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_FILE_VBR,              "Fv", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_FILE_DIRECTORY,        "D"  , "I", SKIN_REFRESH_STATIC),

    TAG(SKIN_TOKEN_IMAGE_PRELOAD,         "xl", "SF|[IP][IP]I", 0|NOBREAK),
    TAG(SKIN_TOKEN_IMAGE_PRELOAD_DISPLAY, "xd", "S|[IT]I", 0),
    TAG(SKIN_TOKEN_IMAGE_BACKDROP,        "X"  , "f", SKIN_REFRESH_STATIC|NOBREAK),
    TAG(SKIN_TOKEN_IMAGE_DISPLAY,         "x", "SF|II", SKIN_REFRESH_STATIC|NOBREAK),
    TAG(SKIN_TOKEN_IMAGE_DISPLAY_9SEGMENT,"x9", "S", 0),

    TAG(SKIN_TOKEN_VIEWPORT_ENABLE,        "Vd" , "S", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_UIVIEWPORT_ENABLE,      "VI" , "S", SKIN_REFRESH_STATIC),

    TAG(SKIN_TOKEN_VIEWPORT_CUSTOMLIST,    "Vp" , "IC", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_VIEWPORT_FGCOLOUR,      "Vf" , "s", SKIN_REFRESH_STATIC|NOBREAK),
    TAG(SKIN_TOKEN_VIEWPORT_BGCOLOUR,      "Vb" , "s", SKIN_REFRESH_STATIC|NOBREAK),
    TAG(SKIN_TOKEN_VIEWPORT_TEXTSTYLE,     "Vs" , "S|s", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_VIEWPORT_GRADIENT_SETUP,"Vg" , "SS|s", SKIN_REFRESH_STATIC|NOBREAK),
    TAG(SKIN_TOKEN_VIEWPORT_DRAWONBG,      "VB" , "", SKIN_REFRESH_STATIC|NOBREAK),

    TAG(SKIN_TOKEN_VIEWPORT_CONDITIONAL,   "Vl" , "S[IP][IP][ip][ip]i", 0),
    TAG(SKIN_TOKEN_UIVIEWPORT_LOAD,        "Vi" , "s[IP][IP][ip][ip]i", 0),
    TAG(SKIN_TOKEN_VIEWPORT_LOAD,          "V"  , "[IP][IP][ip][ip]i", 0),

    TAG(SKIN_TOKEN_BATTERY_PERCENT,       "bl" , BAR_PARAMS, SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_BATTERY_VOLTS,         "bv", "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_BATTERY_TIME,          "bt", "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_BATTERY_SLEEPTIME,     "bs", "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_BATTERY_CHARGING,      "bc", "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_BATTERY_CHARGER_CONNECTED, "bp", "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_USB_INSERTED,          "bu", "", SKIN_REFRESH_DYNAMIC),

    TAG(SKIN_TOKEN_RTC_PRESENT,           "cc", "", FEATURE_TAG),
    TAG(SKIN_TOKEN_RTC_DAY_OF_MONTH,      "cd", "", SKIN_RTC_REFRESH),
    TAG(SKIN_TOKEN_RTC_DAY_OF_MONTH_BLANK_PADDED, "ce", "", SKIN_RTC_REFRESH),
    TAG(SKIN_TOKEN_RTC_12HOUR_CFG,        "cf", "", SKIN_RTC_REFRESH),
    TAG(SKIN_TOKEN_RTC_HOUR_24_ZERO_PADDED, "cH", "", SKIN_RTC_REFRESH),
    TAG(SKIN_TOKEN_RTC_HOUR_24,           "ck", "", SKIN_RTC_REFRESH),
    TAG(SKIN_TOKEN_RTC_HOUR_12_ZERO_PADDED, "cI", "", SKIN_RTC_REFRESH),
    TAG(SKIN_TOKEN_RTC_HOUR_12,           "cl", "", SKIN_RTC_REFRESH),
    TAG(SKIN_TOKEN_RTC_MONTH,             "cm", "", SKIN_RTC_REFRESH),
    TAG(SKIN_TOKEN_RTC_MINUTE,            "cM", "", SKIN_RTC_REFRESH),
    TAG(SKIN_TOKEN_RTC_SECOND,            "cS", "", SKIN_RTC_REFRESH),
    TAG(SKIN_TOKEN_RTC_YEAR_2_DIGITS,     "cy", "", SKIN_RTC_REFRESH),
    TAG(SKIN_TOKEN_RTC_YEAR_4_DIGITS,     "cY", "", SKIN_RTC_REFRESH),
    TAG(SKIN_TOKEN_RTC_AM_PM_UPPER,       "cP", "", SKIN_RTC_REFRESH),
    TAG(SKIN_TOKEN_RTC_AM_PM_LOWER,       "cp", "", SKIN_RTC_REFRESH),
    TAG(SKIN_TOKEN_RTC_WEEKDAY_NAME,      "ca", "", SKIN_RTC_REFRESH),
    TAG(SKIN_TOKEN_RTC_MONTH_NAME,        "cb", "", SKIN_RTC_REFRESH),
    TAG(SKIN_TOKEN_RTC_DAY_OF_WEEK_START_MON, "cu", "", SKIN_RTC_REFRESH),
    TAG(SKIN_TOKEN_RTC_DAY_OF_WEEK_START_SUN, "cw", "", SKIN_RTC_REFRESH),

    TAG(SKIN_TOKEN_METADATA_ARTIST,       "ia", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_METADATA_COMPOSER,     "ic", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_METADATA_ALBUM,        "id", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_METADATA_ALBUM_ARTIST, "iA", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_METADATA_GROUPING,     "iG", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_METADATA_GENRE,        "ig", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_METADATA_DISC_NUMBER,  "ik", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_METADATA_TRACK_NUMBER, "in", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_METADATA_TRACK_TITLE,  "it", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_METADATA_VERSION,      "iv", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_METADATA_YEAR,         "iy", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_METADATA_COMMENT,      "iC", "", SKIN_REFRESH_STATIC),

    TAG(SKIN_TOKEN_METADATA_ARTIST,       "Ia", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_METADATA_COMPOSER,     "Ic", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_METADATA_ALBUM,        "Id", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_METADATA_ALBUM_ARTIST, "IA", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_METADATA_GROUPING,     "IG", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_METADATA_GENRE,        "Ig", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_METADATA_DISC_NUMBER,  "Ik", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_METADATA_TRACK_NUMBER, "In", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_METADATA_TRACK_TITLE,  "It", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_METADATA_VERSION,      "Iv", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_METADATA_YEAR,         "Iy", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_METADATA_COMMENT,      "IC", "", SKIN_REFRESH_STATIC),

    TAG(SKIN_TOKEN_SOUND_PITCH,           "Sp", "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_SOUND_SPEED,           "Ss", "", SKIN_REFRESH_DYNAMIC),

    TAG(SKIN_TOKEN_VLED_HDD,              "lh", "", SKIN_REFRESH_DYNAMIC),

    TAG(SKIN_TOKEN_MAIN_HOLD,             "mh", "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_REMOTE_HOLD,           "mr", "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_REPEAT_MODE,           "mm", "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_PLAYBACK_STATUS,       "mp", "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_BUTTON_VOLUME,         "mv", "|D", SKIN_REFRESH_DYNAMIC),

    TAG(SKIN_TOKEN_PEAKMETER,             "pm", "", SKIN_REFRESH_PEAK_METER),
    TAG(SKIN_TOKEN_PEAKMETER_LEFT,        "pL", BAR_PARAMS, SKIN_REFRESH_PEAK_METER),
    TAG(SKIN_TOKEN_PEAKMETER_RIGHT,       "pR", BAR_PARAMS, SKIN_REFRESH_PEAK_METER),

    TAG(SKIN_TOKEN_PLAYER_PROGRESSBAR,    "pf", "", SKIN_REFRESH_DYNAMIC|SKIN_REFRESH_PLAYER_PROGRESS),
    TAG(SKIN_TOKEN_PROGRESSBAR,           "pb" , BAR_PARAMS, SKIN_REFRESH_PLAYER_PROGRESS),
    TAG(SKIN_TOKEN_VOLUME,                "pv" , BAR_PARAMS, SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_TRACK_ELAPSED_PERCENT, "px", "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_TRACK_TIME_ELAPSED,    "pc", "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_TRACK_TIME_REMAINING,  "pr", "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_TRACK_LENGTH,          "pt", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_TRACK_LENGTH,          "Pt", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_TRACK_STARTING,        "pS" , "|D", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_TRACK_ENDING,          "pE" , "|D", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_PLAYLIST_POSITION,     "pp", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_PLAYLIST_PERCENT,      "pP", BAR_PARAMS, SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_PLAYLIST_ENTRIES,      "pe", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_PLAYLIST_NAME,         "pn", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_PLAYLIST_SHUFFLE,      "ps", "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_PLAYLIST_ELAPSED_PERCENT, "pX", BAR_PARAMS, SKIN_REFRESH_DYNAMIC),

    TAG(SKIN_TOKEN_DATABASE_PLAYCOUNT,    "rp", "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_DATABASE_RATING,       "rr", "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_DATABASE_AUTOSCORE,    "ra", "", SKIN_REFRESH_DYNAMIC),

    TAG(SKIN_TOKEN_REPLAYGAIN,            "rg", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_CROSSFADE,             "xf", "", SKIN_REFRESH_DYNAMIC),

    TAG(SKIN_TOKEN_HAVE_TUNER,            "tp", "", FEATURE_TAG),
    TAG(SKIN_TOKEN_TUNER_TUNED,           "tt", "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_TUNER_SCANMODE,        "tm", "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_TUNER_STEREO,          "ts", "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_TUNER_MINFREQ,         "ta", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_TUNER_MAXFREQ,         "tb", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_TUNER_CURFREQ,         "tf", "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_TUNER_RSSI,            "tr", BAR_PARAMS, SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_TUNER_RSSI_MIN,        "tl", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_TUNER_RSSI_MAX,        "th", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_PRESET_ID,             "Ti", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_PRESET_NAME,           "Tn", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_PRESET_FREQ,           "Tf", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_PRESET_COUNT,          "Tc", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_HAVE_RDS,              "tx", "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_RDS_NAME,              "ty", "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_RDS_TEXT,              "tz", "", SKIN_REFRESH_DYNAMIC),

    TAG(SKIN_TOKEN_SUBLINE_SCROLL,        "s", "", SKIN_REFRESH_SCROLL),
    TAG(SKIN_TOKEN_SUBLINE_TIMEOUT,       "t"  , "D|d", 0),

    TAG(SKIN_TOKEN_ENABLE_THEME,          "we", "", 0|NOBREAK),
    TAG(SKIN_TOKEN_DISABLE_THEME,         "wd", "", 0|NOBREAK),
    TAG(SKIN_TOKEN_DRAW_INBUILTBAR,       "wi", "", SKIN_REFRESH_STATIC|NOBREAK),

    TAG(SKIN_TOKEN_LOAD_FONT,             "Fl" , "IF|I", 0|NOBREAK),
    TAG(SKIN_TOKEN_ALBUMART_LOAD,         "Cl" , "[iP][iP][iP][iP]|ss", 0|NOBREAK),
    TAG(SKIN_TOKEN_ALBUMART_DISPLAY,      "Cd" , "", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_ALBUMART_FOUND,        "C" , "", SKIN_REFRESH_STATIC),


    TAG(SKIN_TOKEN_LIST_TITLE_TEXT,       "Lt" , "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_LIST_ITEM_TEXT,        "LT", "|IS",  SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_LIST_ITEM_ROW,         "LR", "",  SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_LIST_ITEM_COLUMN,      "LC", "",  SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_LIST_ITEM_NUMBER,      "LN", "",  SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_LIST_TITLE_ICON,       "Li" , "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_LIST_ITEM_ICON,        "LI", "|IS",  SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_LIST_ITEM_CFG,         "Lb" , "Sii|S", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_LIST_ITEM_IS_SELECTED, "Lc" , "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_LIST_NEEDS_SCROLLBAR,  "LB", BAR_PARAMS, SKIN_REFRESH_DYNAMIC),

    TAG(SKIN_TOKEN_TOP_QUICKSETTING_NAME,    "QT" , "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_TOP_QUICKSETTING_VALUE,   "Qt" , "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_RIGHT_QUICKSETTING_NAME,  "QR" , "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_RIGHT_QUICKSETTING_VALUE, "Qr" , "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_BOTTOM_QUICKSETTING_NAME, "QB" , "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_BOTTOM_QUICKSETTING_VALUE,"Qb" , "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_LEFT_QUICKSETTING_NAME,   "QL" , "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_LEFT_QUICKSETTING_VALUE,  "Ql" , "", SKIN_REFRESH_DYNAMIC),
    /* quaver (UTL-T30): %Qf, the playing song is in Favourites */
    TAG(SKIN_TOKEN_QUAVER_LIKED,             "Qf" , "", SKIN_REFRESH_DYNAMIC),
    /* quaver (B1-T27): %Qs, the sleep timer's time left ("1h 15min") */
    TAG(SKIN_TOKEN_QUAVER_SLEEP_LEFT,        "Qs" , "", SKIN_REFRESH_DYNAMIC),
    /* quaver (B1-T33): %Qj, Line's jump button: 0 none, 1 Jump to top
     * (after the last item), 2 Jump to bottom (before the first) */
    TAG(SKIN_TOKEN_QUAVER_LIST_JUMP,         "Qj" , "", SKIN_REFRESH_DYNAMIC),
    /* quaver (B1-T33): %Qn(offset) / %Qm(offset), a list item's track
     * number ("03") and the rest ("Song"); offset as %LT */
    TAG(SKIN_TOKEN_QUAVER_TRACK_NUMBER,      "Qn" , "|IS", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_QUAVER_TRACK_TITLE,       "Qm" , "|IS", SKIN_REFRESH_DYNAMIC),
    /* quaver (B1-T43): %Qd(offset), a podcast row's detail line ("2026-03-01
     * · 23 min left", "3 new"); %Qg(offset), the episode is played. Empty
     * in other lists; offset as %LT */
    TAG(SKIN_TOKEN_QUAVER_LIST_DETAIL,       "Qd" , "|IS", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_QUAVER_LIST_PLAYED,       "Qg" , "|IS", SKIN_REFRESH_DYNAMIC),
    /* quaver (B1-T51): %Qh, what Line's Home shows: the item selected,
     * a frame of the slide to Settings, or Settings (QUAVER_HOME_* in
     * apps/quaver.h); nothing when the list drawn last isn't Home */
    TAG(SKIN_TOKEN_QUAVER_HOME,              "Qh" , "", SKIN_REFRESH_DYNAMIC),
    /* quaver (B1-T50): %Qx, the playback speed ("1.5x"), empty at 1x */
    TAG(SKIN_TOKEN_QUAVER_SPEED,             "Qx" , "", SKIN_REFRESH_DYNAMIC),
    /* quaver (B1-T58): the resume card at the top of Music and Podcasts:
     * %Qc(offset) the item is the card (offset as %LT); %Qa it has a
     * cover; %Qw draws the cover, %Qo a rounded border and %Qp the
     * progress line's filled part, in the viewport's colours */
    TAG(SKIN_TOKEN_QUAVER_CARD,              "Qc" , "|IS", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_QUAVER_CARD_HAS_COVER,    "Qa" , "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_QUAVER_CARD_COVER,        "Qw" , "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_QUAVER_CARD_BORDER,       "Qo" , "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_QUAVER_CARD_PROGRESS,     "Qp" , "", SKIN_REFRESH_DYNAMIC),
    /* quaver (B1-T60): a podcast show page (its episode list). %Qi, the
     * header shown above the list: 1 the description item is selected, 2
     * the newest episode is (the header above it), else nothing. %Qk, the
     * show has a cover. %Qe(line,lines), a line of the description wrapped
     * to the viewport's width in its font, "…" ending line `lines` if
     * there's more. %Qv(radius) draws the cover (decoded when the page
     * opened), centred in the viewport, after its text, as %Cd (B1-T64),
     * its corners rounded to `radius` px, anti-aliased over it in the
     * viewport's background colour (B1-T65; 0 or none: square) */
    TAG(SKIN_TOKEN_QUAVER_SHOW_HEADER,       "Qi" , "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_QUAVER_SHOW_HAS_COVER,    "Qk" , "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_QUAVER_SHOW_DESC_LINE,    "Qe" , "II", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_QUAVER_SHOW_COVER,        "Qv" , "|I", SKIN_REFRESH_DYNAMIC|NOBREAK),
    /* quaver (B1-T62): the title of the podcast chapter playing, nothing
     * for an episode without chapters or anything else */
    TAG(SKIN_TOKEN_QUAVER_CHAPTER,           "Qy" , "", SKIN_REFRESH_DYNAMIC),
    /* quaver (B1-T66): %Cd%Qu(radius) rounds the album art drawn in this
     * viewport, each time it's drawn: the part of the viewport outside a
     * rounded rectangle of `radius` px is filled with the viewport's
     * foreground colour (the page), anti-aliased over the art (as %Qv) */
    TAG(SKIN_TOKEN_QUAVER_ART_ROUND,         "Qu" , "I", SKIN_REFRESH_STATIC|NOBREAK),
    /* quaver (KM-T07): Line's Home's list layer, drawn by the firmware
     * (apps/quaver_home.c): %QD(1) the muted text colour, %QD(2) the
     * accent (their viewport's %Vf), then %QD(0) draws. B1-T74: %QD(3),
     * in a status bar viewport, the card's progress while nothing plays */
    TAG(SKIN_TOKEN_QUAVER_HOME_DRAW,         "QD" , "I", SKIN_REFRESH_DYNAMIC),
    /* quaver (B1-T74): what Home's Player resumes while nothing plays
     * (nothing while something does, or if there's none): %QP(1) its
     * title, %QP(2) the artist, %QP(3) the album; %?QP(1)<…|…> tells */
    TAG(SKIN_TOKEN_QUAVER_LAST,              "QP" , "I", SKIN_REFRESH_DYNAMIC),
    /* quaver (KM-T02): Kids Mode, %if(%QK,=,2): 1 on, 2 on with nothing
     * allowed */
    TAG(SKIN_TOKEN_QUAVER_KIDS,              "QK" , "", SKIN_REFRESH_DYNAMIC),
    /* quaver (PT-T04): the Pomodoro's time left, m:ss or h:mm:ss; nothing
     * with no timer or on its own screen. %?QF<running|paused|none> */
    TAG(SKIN_TOKEN_QUAVER_POMODORO,          "QF" , "", SKIN_REFRESH_DYNAMIC),
    /* quaver (B1-T91): Bluetooth, for the status bar's icon: 1 on (also
     * searching or connecting), 2 a device connected, nothing when off or
     * not built in. %?QW<on|connected|off> */
    TAG(SKIN_TOKEN_QUAVER_BLUETOOTH,         "QW" , "", SKIN_REFRESH_DYNAMIC),

    /* This uses the bar tag params also but the first item can be a string
     * and we don't allow no params. */
    TAG(SKIN_TOKEN_SETTING,               "St" , "[Sip]|[ip][ip][ip]s*", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_TRANSLATEDSTRING,      "Sx" , "S", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_LANG_IS_RTL,           "Sr" , "", SKIN_REFRESH_STATIC),

    /* HACK Alert (jdgordon): The next two tags have hacks so we could
     * add a S param at the front without breaking old skins.
     * [SD]D <- handled by the callback, allows SD or S or D params
     * [SI]III[SI]|SN <- SIIIIS|S or IIIIS|S
     *  keep in sync with parse_touchregion() and parse_lasttouch() */
    TAG(SKIN_TOKEN_LASTTOUCH,     "Tl" , "|[SD]D", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_TOUCHREGION,   "T"  , "[Sip][ip][ip][ip][Sip]|S*", 0|NOBREAK),
    TAG(SKIN_TOKEN_HAVE_TOUCH,    "Tp", "", SKIN_REFRESH_STATIC),

    TAG(SKIN_TOKEN_CURRENT_SCREEN,"cs", "", SKIN_REFRESH_DYNAMIC),

    TAG(SKIN_TOKEN_HAVE_RECORDING,"Rp"   , "", FEATURE_TAG),
    TAG(SKIN_TOKEN_IS_RECORDING,  "Rr"   , "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_REC_FREQ,      "Rf"   , "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_REC_ENCODER,   "Re"   , "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_REC_BITRATE,   "Rb"   , "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_REC_MONO,      "Rm"   , "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_REC_SECONDS,   "Rs"   , "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_REC_MINUTES,   "Rn"   , "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_REC_HOURS,     "Rh"   , "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_REC_SIZE,      "RS"   , "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_REC_PRERECORD, "RP"   , "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_REC_CLIPCOUNT, "Rc"   , "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_REC_TRIGGER,   "Rt"   , "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_REC_WARNING,   "Rw"   , "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_REC_SOURCE,    "Ri"   , "", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_REC_GAIN,      "Rg"   , "", SKIN_REFRESH_DYNAMIC),

    /* Skin variables */
    TAG(SKIN_TOKEN_VAR_SET,       "vs",   "SSi|I", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_VAR_GETVAL,    "vg",   "S", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_VAR_TIMEOUT,   "vl",   "S|D", SKIN_REFRESH_DYNAMIC),

    TAG(SKIN_TOKEN_SUBSTRING,     "ss",   "IiT|s", SKIN_REFRESH_DYNAMIC),
    TAG(SKIN_TOKEN_DRAWRECTANGLE, "dr",   "[IP][IP][ip][ip]|ss", SKIN_REFRESH_STATIC),
    TAG(SKIN_TOKEN_UNKNOWN,       ""  ,   "", 0)
    /* Keep this here to mark the end of the table */
};

/* A table of legal escapable characters */
static const char legal_escape_characters[] = "%(,);#<|>";

/*
 * Just does a straight search through the tag table to find one by
 * the given name, n denotes command length and length name will be truncated to
 */
static const struct tag_info* search_tag(const char* name, int n)
{
    const struct tag_info* current = legal_tags;

    /*
     * Continue searching so long as we have a non-empty name string
     * and the name of the current element doesn't match the name
     * we're searching for, param_pos contains the length of name
     * including the Null \0 character
     */

    while(current->param_pos > 1
      && (current->param_pos != n || strncmp(current->name, name, n - 1) != 0))
    {
        current++;
    }

    if(current->param_pos <= 1) /*param_pos of 1 is an empty string '\0'*/
    {
        //DEBUGF("!NOT FOUND! %s %d %.*s\n", __func__, -1, n-1, name);
        return NULL;
    }
    else
    {
        //DEBUGF("%s %d %s\n", __func__, current->type, current->name);
        return current;
    }

}

/* Searches through the legal escape characters string */
int find_escape_character(char lookup)
{
    const char* current = legal_escape_characters;
    while(*current != lookup && *current != '\0')
        current++;

    if(*current == lookup && *current)
        return 1;
    else
        return 0;
}

/*
 * Finds a tag by name and returns its parameter list, or an empty
 * string if the tag is not found in the table
 */
const struct tag_info* find_tag(const char *name)
{
    /* First we check three then two characters after the '%', then a single char */
    const struct tag_info *tag = NULL;
    int i = MAX_TAG_LENGTH;
    while (!tag && i > 1)
    {
        tag = search_tag(name, i);
        i--;
    }
    return tag;
}

