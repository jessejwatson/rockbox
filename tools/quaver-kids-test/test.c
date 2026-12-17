/* Host test for part 1 of apps/quaver_kids.c, see run.sh.
 * SPDX-License-Identifier: GPL-2.0-or-later */
#define QUAVER_KIDS_HOST_TEST
enum { QUAVER_KIDS_PLAYLIST = 0, QUAVER_KIDS_ALBUM, QUAVER_KIDS_ARTIST,
       QUAVER_KIDS_PODCAST, QUAVER_KIDS_KINDS };
#include "../../apps/quaver_kids.c"

static int failed;
#define OK(what) do { bool ok_ = (what); failed += !ok_; \
    printf("%s %s:%d %s\n", ok_ ? "ok  " : "FAIL", __func__, __LINE__, #what); } while (0)

static void feed(void (*f)(char *), const char *s)
{
    char b[QK_LINE];
    snprintf(b, sizeof(b), "%s", s);
    f(b);
}

static bool header(const char *s)
{
    char b[QK_LINE];
    snprintf(b, sizeof(b), "%s", s);
    return qk_cfg_header(b);
}

static void hash(void)
{
    static uint64_t h[10000];
    char pin[16];
    bool unique = true;
    OK(qk_hash("0123456789abcdef", "1234") == 0x9e9bcfa3f86b647dull);
    OK(qk_hash("0123456789abcdef", "0000") == 0x7b6de6d1a99dafd2ull);
    OK(qk_hash("00000000deadbeef", "9075") == 0x1e4d6a83c580307full);
    for (int i = 0; i < 10000; i += 7)
    {
        snprintf(pin, sizeof(pin), "%04d", i);
        h[i] = qk_hash("0123456789abcdef", pin);
        for (int j = 0; j < i; j += 7)
            unique = unique && h[i] != h[j];
    }
    OK(unique);
}

static void config(void)
{
    qk_cfg_reset();
    OK(header("quaver-kids 1"));
    OK(header("\xef\xbb\xbfquaver-kids 1\r"));
    OK(!header("quaver-kids 2"));
    OK(!header("pin 0123456789abcdef 9e9bcfa3f86b647d"));
    feed(qk_cfg_line, "pin 0123456789abcdef 9e9bcfa3f86b647d\r");
    OK(cfg.has_pin && qk_hash(cfg.salt, "1234") == cfg.hash);
    OK(qk_hash(cfg.salt, "1235") != cfg.hash);
    feed(qk_cfg_line, "pin 0123456789abcdef 9e9bcfa3f86b647");
    OK(!cfg.has_pin);
    feed(qk_cfg_line, "pin 0123456789ABCDEF 9e9bcfa3f86b647d");
    OK(!cfg.has_pin);
    feed(qk_cfg_line, "volume_max -20");
    OK(cfg.volume && cfg.volume_max == -20);
    feed(qk_cfg_line, "volume_max off");
    OK(!cfg.volume);
    feed(qk_cfg_line, "daily_minutes 90");
    OK(cfg.daily == 90);
    feed(qk_cfg_line, "daily_minutes 9000");
    OK(cfg.daily == 0);
    feed(qk_cfg_line, "bedtime 19:30 06:30");
    OK(cfg.bed_from == 1170 && cfg.bed_to == 390);
    feed(qk_cfg_line, "bedtime 24:00 06:30");
    OK(cfg.bed_from == cfg.bed_to);
    feed(qk_cfg_line, "bedtime off");
    OK(cfg.bed_from == cfg.bed_to);
}

static void allowed(void)
{
    char big[500];
    qk_cfg_reset();
    feed(qk_cfg_line, "allow playlist /Playlists/Bedtime Songs.m3u8");
    feed(qk_cfg_line, "allow album The Wiggles\tHot Potato");
    feed(qk_cfg_line, "allow album no tab");
    feed(qk_cfg_line, "allow artist Justine Clarke");
    feed(qk_cfg_line, "allow podcast Story Time");
    feed(qk_cfg_line, "allow film Bluey");
    feed(qk_cfg_line, "allow artist ");
    OK(list_count == 4);
    OK(qk_find(QUAVER_KIDS_ALBUM, "hot potato", "THE WIGGLES") >= 0);
    OK(qk_find(QUAVER_KIDS_ALBUM, "Hot Potato", "Someone Else") < 0);
    OK(qk_find(QUAVER_KIDS_ARTIST, "Justine\tClarke ", "") >= 0);
    OK(qk_find(QUAVER_KIDS_ARTIST, "Justine", "") < 0);
    OK(qk_find(QUAVER_KIDS_PODCAST, "Justine Clarke", "") < 0);
    feed(qk_edit_line, "1765962000 + allow podcast News");
    feed(qk_edit_line, "1765962030 - allow album The Wiggles\tHot Potato");
    feed(qk_edit_line, "1765962030 - allow album The Wiggles\tHot Potato");
    OK(cfg.generation == -1);
    feed(qk_cfg_line, "generation 12");
    OK(cfg.generation == 12);
    feed(qk_edit_line, "1765962040 12 + allow artist Play School");
    OK(qk_find(QUAVER_KIDS_ARTIST, "Play School", "") >= 0);
    feed(qk_edit_line, "1765962041 12 - allow artist Play School");
    feed(qk_edit_line, "1765962041 12 12 + allow artist Too Many");
    feed(qk_edit_line, "nonsense");
    feed(qk_edit_line, "1765962030 * allow podcast X");
    OK(list_count == 4);
    OK(qk_find(QUAVER_KIDS_PODCAST, "News", "") >= 0);
    OK(qk_find(QUAVER_KIDS_ALBUM, "Hot Potato", "The Wiggles") < 0);
    OK(qk_find(QUAVER_KIDS_PLAYLIST, "/Playlists/Bedtime Songs.m3u8", "") == 0);
    /* full: no item cut short, and nothing written past the end */
    for (int i = 0; i < 2000; i++)
    {
        snprintf(big, sizeof(big), "%04d%0*d", i, i % 2 ? 4 : 300, 0);
        qk_change(true, QUAVER_KIDS_ARTIST, big, "");
    }
    OK(list_count <= QK_ITEMS && pool_used <= QK_POOL);
    OK(!qk_change(true, QUAVER_KIDS_ARTIST, "0000000000000000000000000000000000000000000000"
                  "0000000000000000000000000000000000000000000000000000000000000000000000000"
                  "0000000000000000000000000000000000000000000000000000000000000000000000000", ""));
}

static void state(void)
{
    feed(qk_state_line, "quaver-kids-state 1");
    feed(qk_state_line, "on 1");
    feed(qk_state_line, "volume_limit -7");
    feed(qk_state_line, "date 2026-12-17");
    feed(qk_state_line, "used 3120");
    feed(qk_state_line, "extra 15");
    feed(qk_state_line, "bedtime_ok 2026-12-16");
    feed(qk_state_line, "tries 3");
    feed(qk_state_line, "on");
    OK(st.on && st.volume_limit == -7 && st.used == 3120 && st.extra == 15 && st.tries == 3);
    OK(!strcmp(st.date, "2026-12-17") && !strcmp(st.bed_ok, "2026-12-16"));
}

static void limits(void)
{
    char b[12];
    cfg.daily = 0;
    OK(qk_left() == -1);
    cfg.daily = 60;
    st.used = 3000;
    st.extra = 0;
    OK(qk_left() == 600);
    st.used = 3600;
    OK(qk_left() == 0);
    qk_extend(15);
    OK(qk_left() == 900);
    cfg.daily = 30; /* lowered: far over, and 15 minutes are still 15 */
    st.extra = 0;
    qk_extend(15);
    OK(qk_left() == 900);

    cfg.bed_from = 1170; cfg.bed_to = 390;
    OK(qk_bedtime(1169) == 0 && qk_bedtime(1170) == 1 && qk_bedtime(1439) == 1);
    OK(qk_bedtime(0) == 2 && qk_bedtime(389) == 2 && qk_bedtime(390) == 0);
    cfg.bed_from = 780; cfg.bed_to = 840;
    OK(qk_bedtime(779) == 0 && qk_bedtime(780) == 1 && qk_bedtime(840) == 0);
    cfg.bed_to = 780;
    OK(qk_bedtime(780) == 0);

    qk_date(b, sizeof(b), 2026, 12, 17, false); OK(!strcmp(b, "2026-12-17"));
    qk_date(b, sizeof(b), 2027, 1, 1, true);    OK(!strcmp(b, "2026-12-31"));
    qk_date(b, sizeof(b), 2028, 3, 1, true);    OK(!strcmp(b, "2028-02-29"));
    qk_date(b, sizeof(b), 2027, 3, 1, true);    OK(!strcmp(b, "2027-02-28"));
}

#define PIN_A "0123456789abcdef 9e9bcfa3f86b647d" /* 1234 */
#define PIN_B "0123456789abcdef 7b6de6d1a99dafd2" /* 0000 */
#define PIN_C "00000000deadbeef 1e4d6a83c580307f" /* 9075 */

static bool pin_is(const char *pin)
{
    return cfg.has_pin && qk_hash(cfg.salt, pin) == cfg.hash;
}

/* kids.cfg read with this generation and PIN; true: the player's was dropped */
static bool next_cfg(const char *gen, const char *pin)
{
    qk_cfg_reset();
    if (gen)
        feed(qk_cfg_line, gen);
    if (pin)
        feed(qk_cfg_line, pin);
    return qk_own_pin();
}

/* A PIN set on the player (KM-T05): B, over kids.cfg's A */
static void own_pin(void)
{
    struct qk_state was = st;
    char text[QK_PIN];

    OK(!next_cfg("generation 5", "pin " PIN_A) && pin_is("1234"));
    qk_pin_text(text);
    OK(!strcmp(text, PIN_A));

    feed(qk_state_line, "pin " PIN_B);
    feed(qk_state_line, "pin_was " PIN_A);
    OK(!next_cfg("generation 5", "pin " PIN_A) && pin_is("0000"));
    OK(!next_cfg("generation 6", "pin " PIN_A) && pin_is("0000")); /* an older companion */
    OK(!next_cfg(NULL, "pin " PIN_A) && pin_is("0000"));
    OK(!next_cfg(NULL, NULL) && pin_is("0000"));                   /* no kids.cfg */
    OK(next_cfg("generation 6", "pin " PIN_B) && pin_is("0000"));  /* it arrived */
    OK(!st.pin[0]);
    OK(!next_cfg("generation 7", "pin " PIN_A) && pin_is("1234"));

    feed(qk_state_line, "pin " PIN_B);
    OK(next_cfg("generation 1", "pin " PIN_C) && pin_is("9075"));  /* a computer's since */

    feed(qk_state_line, "pin " PIN_B);
    feed(qk_state_line, "pin_was -");                              /* the first one */
    OK(!next_cfg("generation 1", NULL) && pin_is("0000"));
    OK(next_cfg("generation 2", "pin " PIN_C) && pin_is("9075"));

    feed(qk_state_line, "pin rubbish");
    OK(next_cfg("generation 3", "pin " PIN_A) && pin_is("1234") && !st.pin[0]);

    /* its line for the companion: there or not */
    feed(qk_state_line, "pin " PIN_B);
    pin_sent = false;
    feed(qk_edit_line, "100 5 pin " PIN_B "\r");
    OK(pin_sent && pin_is("1234"));
    feed(qk_edit_line, "101 5 pin " PIN_A);
    OK(!pin_sent);
    feed(qk_edit_line, "102 pin " PIN_B);
    OK(pin_sent);
    feed(qk_edit_line, "102 5 pin 0123456789abcdef 7b6de6");       /* cut short */
    OK(!pin_sent);
    feed(qk_edit_line, "103 5 + allow podcast pin " PIN_B);
    OK(!pin_sent && list_count == 1);
    st = was;
}

int main(void)
{
    hash();
    config();
    allowed();
    state();
    limits();
    own_pin();
    printf("%d failed\n", failed);
    return failed != 0;
}
