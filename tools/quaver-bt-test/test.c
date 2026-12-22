/* quaver (B-T07): the Bluetooth device manager's core
 * (apps/quaver_bt_devices.c) on the build machine: a scripted stack, fake
 * time, real files in a temporary directory. ./run.sh builds and runs it. */

#include "quaver_bt_test_shim.h"
#include <stdlib.h>

const char *test_root;

#include "../../apps/quaver_bt_devices.c"
#include "../../apps/quaver_bt_snoop.c"

/* the test's own files: the real calls, not the card's */
#undef open
#undef mkdir
#undef rename
#undef remove

/* --- the fake stack: every call recorded -------------------------------- */

static char calls[64][48];
static int ncalls;
static struct quaver_bt_event posted[64];
static int nposted;
static bool connectable;
static long now;
static int failures;

static void call(const char *what, const uint8_t *addr)
{
    char a[18];
    if (ncalls < 64)
        snprintf(calls[ncalls++], sizeof(calls[0]), "%s %s", what,
                 addr ? addr_str(addr, a) : "");
}
static void f_connectable(bool on) { connectable = on; }
static void f_discover(bool on) { call(on ? "discover" : "discover-stop", NULL); }
static void f_connect(const uint8_t *a) { call("connect", a); }
static void f_disconnect(const uint8_t *a) { call("disconnect", a); }
static void f_ssp(const uint8_t *a, bool yes) { call(yes ? "ssp-yes" : "ssp-no", a); }
static void f_remove(const uint8_t *a) { call("remove-bond", a); }
static void f_post(const struct quaver_bt_event *ev)
{
    if (ev->kind != QUAVER_BT_EV_CHANGED && nposted < 64)
        posted[nposted++] = *ev;
}
static long f_time(void) { return 1766000000 + now / HZ; }
static void f_log(const char *l) { if (getenv("V")) printf("    log: %s\n", l); }

static const struct quaver_bt_gap_ops gap = {
    f_connectable, f_discover, f_connect, f_disconnect, f_ssp, f_remove, NULL,
};
static const struct dm_ops ops = { &gap, f_post, f_time, f_log };

static void reset_record(void) { ncalls = 0; nposted = 0; }

static bool called(const char *what, const uint8_t *addr)
{
    char want[48], a[18];
    snprintf(want, sizeof(want), "%s %s", what, addr ? addr_str(addr, a) : "");
    for (int i = 0; i < ncalls; i++)
        if (!strcmp(calls[i], want))
            return true;
    return false;
}
static int count_calls(const char *what)
{
    int n = 0;
    for (int i = 0; i < ncalls; i++)
        n += !strncmp(calls[i], what, strlen(what)) && calls[i][strlen(what)] == ' ';
    return n;
}
static int count_posted(int kind)
{
    int n = 0;
    for (int i = 0; i < nposted; i++)
        n += posted[i].kind == kind;
    return n;
}

#define CHECK(c) do { if (!(c)) { printf("  FAIL %s:%d: %s\n", __FILE__, __LINE__, #c); failures++; } } while (0)

/* run the clock forward, calling the timer as the glue's thread would */
static void run_for(long ticks)
{
    long end = now + ticks;
    while (now < end)
    {
        long next = dm_tick(now);
        long step = next < 0 || now + next > end ? end - now : (next ? next : 1);
        now += step;
    }
    dm_tick(now);
}

static void ev(int kind, const uint8_t *addr, int reason)
{
    struct quaver_bt_gap_event e;
    memset(&e, 0, sizeof(e));
    e.kind = kind;
    memcpy(e.addr, addr, 6);
    e.reason = reason;
    dm_event(&e, now);
}
static void ev_found(const uint8_t *addr, const char *name, int rssi)
{
    struct quaver_bt_gap_event e;
    memset(&e, 0, sizeof(e));
    e.kind = QUAVER_BT_GAP_FOUND;
    memcpy(e.addr, addr, 6);
    snprintf(e.name, sizeof(e.name), "%s", name);
    e.rssi = rssi;
    dm_event(&e, now);
}
static void ev_confirm_req(const uint8_t *addr, uint32_t num, bool jw)
{
    struct quaver_bt_gap_event e;
    memset(&e, 0, sizeof(e));
    e.kind = QUAVER_BT_GAP_CONFIRM;
    memcpy(e.addr, addr, 6);
    e.num = num;
    e.just_works = jw;
    dm_event(&e, now);
}

static const uint8_t AIRPODS[6] = { 0xa1, 0xb2, 0xc3, 0xd4, 0xe5, 0x01 };
static const uint8_t CAR[6]     = { 0xa1, 0xb2, 0xc3, 0xd4, 0xe5, 0x02 };
static const uint8_t JBL[6]     = { 0xa1, 0xb2, 0xc3, 0xd4, 0xe5, 0x03 };
static const uint8_t STRANGER[6]= { 0xa1, 0xb2, 0xc3, 0xd4, 0xe5, 0x04 };
static const uint8_t SONY[6]    = { 0xa1, 0xb2, 0xc3, 0xd4, 0xe5, 0x05 };

static char dir[256];

static void write_devices(const char *text)
{
    char p[512];
    snprintf(p, sizeof(p), "%s/.quaver", dir);
    mkdir(p, 0777);
    snprintf(p, sizeof(p), "%s/.quaver/bluetooth", dir);
    mkdir(p, 0777);
    snprintf(p, sizeof(p), "%s/.quaver/bluetooth/devices.txt", dir);
    FILE *f = fopen(p, "w");
    fputs(text, f);
    fclose(f);
}
static bool file_has(const char *needle)
{
    char p[512], buf[4096] = "";
    snprintf(p, sizeof(p), "%s/.quaver/bluetooth/devices.txt", dir);
    FILE *f = fopen(p, "r");
    if (!f)
        return false;
    size_t n = fread(buf, 1, sizeof(buf) - 1, f);
    buf[n] = 0;
    fclose(f);
    return strstr(buf, needle) != NULL;
}
static const struct dm_dev *dev(const uint8_t *a)
{
    int i = dev_find(a);
    return i < 0 ? NULL : &dm.dev[i];
}

static const char *TWO =
    "v1\n"
    "a1:b2:c3:d4:e5:01|a2dp,|7|1765000000|AirPods Pro\n"
    "a1:b2:c3:d4:e5:02|a2dp,|3|1764000000|Car Audio\n";

static void start(const char *file)
{
    char p[512];
    snprintf(p, sizeof(p), "%s/.quaver/bluetooth/devices.txt", dir);
    unlink(p);
    snprintf(p, sizeof(p), "%s/.quaver/bluetooth/devices.txt.tmp", dir);
    unlink(p);
    if (file)
        write_devices(file);
    now = 1000;
    reset_record();
    dm.on = false;
    dm_start(&ops, now);
}

#define TEST(name) static void name(void)

TEST(power_on_pages_last_device_three_tries)
{
    start(TWO);
    CHECK(connectable);
    run_for(0);
    CHECK(called("connect", AIRPODS));          /* the last connected: order 7 */
    CHECK(!called("connect", CAR));
    CHECK(dev(AIRPODS)->link == QUAVER_BT_CONNECTING);
    ev(QUAVER_BT_GAP_CONNECT_FAILED, AIRPODS, HCI_PAGE_TIMEOUT);
    reset_record();
    run_for(2 * HZ - 1);
    CHECK(count_calls("connect") == 0);         /* backing off: 2 s */
    run_for(1);
    CHECK(count_calls("connect") == 1);
    ev(QUAVER_BT_GAP_CONNECT_FAILED, AIRPODS, HCI_PAGE_TIMEOUT);
    reset_record();
    run_for(5 * HZ - 1);
    CHECK(count_calls("connect") == 0);         /* then 5 s */
    run_for(1);
    CHECK(count_calls("connect") == 1);
    ev(QUAVER_BT_GAP_CONNECTED, AIRPODS, 0);
    CHECK(dev(AIRPODS)->link == QUAVER_BT_CONNECTED);
    CHECK(count_posted(QUAVER_BT_EV_CONNECTED) == 1);
    CHECK(dev(AIRPODS)->order == 8);
    CHECK(file_has("a1:b2:c3:d4:e5:01|a2dp,|8|"));
}

TEST(power_on_gives_up_quietly_and_stays_connectable)
{
    start(TWO);
    run_for(0);
    for (int t = 0; t < 3; t++)                 /* nothing ever answers */
        run_for(20 * HZ);
    CHECK(count_calls("connect") == 3);
    CHECK(count_calls("disconnect") == 3);      /* each try cancelled */
    CHECK(dev(AIRPODS)->link == QUAVER_BT_IDLE);
    CHECK(count_posted(QUAVER_BT_EV_FAILED) == 0);  /* no toast: automatic */
    CHECK(connectable);
    reset_record();
    run_for(120 * HZ);
    CHECK(count_calls("connect") == 0);         /* done: they connect in */
    /* AirPods out of the case connect in themselves */
    ev(QUAVER_BT_GAP_CONNECTED, AIRPODS, 0);
    CHECK(dev(AIRPODS)->link == QUAVER_BT_CONNECTED);
    CHECK(count_posted(QUAVER_BT_EV_CONNECTED) == 1);
}

TEST(link_loss_reconnects_from_one_second)
{
    start(TWO);
    run_for(0);
    ev(QUAVER_BT_GAP_CONNECTED, AIRPODS, 0);
    reset_record();
    ev(QUAVER_BT_GAP_DISCONNECTED, AIRPODS, HCI_CONN_TIMEOUT);
    CHECK(count_posted(QUAVER_BT_EV_DISCONNECTED) == 1);
    CHECK(dev(AIRPODS)->link == QUAVER_BT_CONNECTING);
    run_for(HZ - 1);
    CHECK(count_calls("connect") == 0);
    run_for(1);
    CHECK(called("connect", AIRPODS));
    ev(QUAVER_BT_GAP_CONNECTED, AIRPODS, 0);
    CHECK(dev(AIRPODS)->link == QUAVER_BT_CONNECTED);
    CHECK(dev(AIRPODS)->bonded);                /* the key never dropped */
}

TEST(lmp_timeout_and_profile_drop_reconnect_too)
{
    start(TWO);
    run_for(0);
    ev(QUAVER_BT_GAP_CONNECTED, AIRPODS, 0);
    reset_record();
    ev(QUAVER_BT_GAP_DISCONNECTED, AIRPODS, HCI_LMP_TIMEOUT);
    run_for(HZ);
    CHECK(called("connect", AIRPODS));
    ev(QUAVER_BT_GAP_CONNECTED, AIRPODS, 0);
    reset_record();
    ev(QUAVER_BT_GAP_DISCONNECTED, AIRPODS, 0);         /* A2DP dropped, link up */
    run_for(HZ);
    CHECK(called("connect", AIRPODS));
}

TEST(put_away_or_switched_off_doesnt_page)
{
    static const int reasons[] = { HCI_REMOTE_USER, HCI_REMOTE_POWER_OFF };
    for (int r = 0; r < 2; r++)
    {
        start(TWO);
        run_for(0);
        ev(QUAVER_BT_GAP_CONNECTED, AIRPODS, 0);
        reset_record();
        ev(QUAVER_BT_GAP_DISCONNECTED, AIRPODS, reasons[r]);
        CHECK(count_posted(QUAVER_BT_EV_DISCONNECTED) == 1);
        run_for(60 * HZ);
        CHECK(count_calls("connect") == 0);
        CHECK(dev(AIRPODS)->link == QUAVER_BT_IDLE);
        CHECK(connectable);
    }
}

TEST(incoming_from_another_bonded_device_wins_the_reconnect)
{
    start(TWO);
    run_for(0);                                 /* paging the AirPods */
    ev(QUAVER_BT_GAP_CONNECTED, CAR, 0);                /* the car connects in */
    CHECK(dev(CAR)->link == QUAVER_BT_CONNECTED);
    CHECK(dev(AIRPODS)->link == QUAVER_BT_IDLE);
    CHECK(dm.rc.idx < 0);
    reset_record();
    run_for(60 * HZ);
    CHECK(count_calls("connect") == 0);
    ev(QUAVER_BT_GAP_CONNECT_FAILED, AIRPODS, HCI_PAGE_TIMEOUT);  /* the late answer */
    CHECK(dev(AIRPODS)->link == QUAVER_BT_IDLE);
    CHECK(count_posted(QUAVER_BT_EV_FAILED) == 0);
}

TEST(key_missing_stops_and_the_next_connect_pairs)
{
    start(TWO);
    run_for(0);
    ev(QUAVER_BT_GAP_CONNECT_FAILED, AIRPODS, HCI_KEY_MISSING);
    CHECK(dev(AIRPODS)->key_missing);
    CHECK(dev(AIRPODS)->bonded);                /* not forgotten */
    CHECK(file_has("a2dp,rekey,"));
    reset_record();
    run_for(60 * HZ);
    CHECK(count_calls("connect") == 0);         /* retrying can't help */
    dm_connect(AIRPODS, now);                   /* the user taps it */
    CHECK(called("remove-bond", AIRPODS));
    CHECK(called("connect", AIRPODS));
    CHECK(dev(AIRPODS)->link == QUAVER_BT_PAIRING);
    ev_confirm_req(AIRPODS, 0, true);
    CHECK(called("ssp-yes", AIRPODS));
    ev(QUAVER_BT_GAP_BONDED, AIRPODS, 0);
    ev(QUAVER_BT_GAP_CONNECTED, AIRPODS, 0);
    CHECK(!dev(AIRPODS)->key_missing);
    CHECK(!file_has("rekey"));
    /* and a restart doesn't page a device that needs pairing */
    start("v1\na1:b2:c3:d4:e5:01|a2dp,rekey,|7|0|AirPods Pro\n");
    run_for(0);
    CHECK(count_calls("connect") == 0);
}

TEST(pair_numeric_comparison)
{
    start(NULL);
    dm_search(true);
    CHECK(called("discover", NULL));
    ev_found(JBL, "JBL Flip 5", -60);
    ev_found(STRANGER, "", -80);
    struct quaver_bt_device list[16];
    int n = dm_list(list, 16);
    CHECK(n == 2);
    CHECK(!strcmp(list[0].name, "JBL Flip 5"));
    CHECK(!strcmp(list[1].name, "a1:b2:c3:d4:e5:04"));  /* no name yet */
    reset_record();
    dm_pair(JBL, now);
    CHECK(called("discover-stop", NULL));       /* paging goes faster */
    CHECK(called("connect", JBL));
    ev_confirm_req(JBL, 1482913, false);
    CHECK(count_posted(QUAVER_BT_EV_CONFIRM) == 1);
    CHECK(posted[0].passkey == 482913);
    CHECK(!called("ssp-yes", JBL));             /* the user answers */
    dm_confirm(JBL, true);
    CHECK(called("ssp-yes", JBL));
    ev(QUAVER_BT_GAP_BONDED, JBL, 0);
    CHECK(file_has("a1:b2:c3:d4:e5:03"));
    ev(QUAVER_BT_GAP_CONNECTED, JBL, 0);
    CHECK(dev(JBL)->link == QUAVER_BT_CONNECTED);
    n = dm_list(list, 16);
    CHECK(list[0].paired && !memcmp(list[0].addr, JBL, 6));
}

TEST(pair_refused_by_the_user)
{
    start(NULL);
    dm_search(true);
    ev_found(JBL, "JBL Flip 5", -60);
    dm_pair(JBL, now);
    ev_confirm_req(JBL, 123456, false);
    reset_record();
    dm_confirm(JBL, false);
    CHECK(called("ssp-no", JBL));
    ev(QUAVER_BT_GAP_CONNECT_FAILED, JBL, HCI_AUTH_FAILURE);
    CHECK(count_posted(QUAVER_BT_EV_FAILED) == 1);
    CHECK(!dev(JBL)->bonded);
    CHECK(!file_has("e5:03"));
}

TEST(strangers_are_refused)
{
    start(TWO);
    reset_record();
    ev_confirm_req(STRANGER, 111111, true);     /* unasked pairing */
    CHECK(called("ssp-no", STRANGER));
    ev_confirm_req(CAR, 111111, true);          /* even a bonded one */
    CHECK(called("ssp-no", CAR));
    ev(QUAVER_BT_GAP_CONNECTED, STRANGER, 0);
    CHECK(called("disconnect", STRANGER));
    CHECK(count_posted(QUAVER_BT_EV_CONFIRM) == 0);
}

TEST(user_connect_fails_with_one_toast)
{
    start(TWO);
    run_for(0);
    ev(QUAVER_BT_GAP_CONNECTED, AIRPODS, 0);
    reset_record();
    dm_connect(CAR, now);
    CHECK(called("disconnect", AIRPODS));       /* one at a time */
    ev(QUAVER_BT_GAP_DISCONNECTED, AIRPODS, HCI_LOCAL_HOST);
    run_for(0);
    CHECK(called("connect", CAR));
    for (int t = 0; t < 3; t++)
    {
        ev(QUAVER_BT_GAP_CONNECT_FAILED, CAR, HCI_PAGE_TIMEOUT);
        run_for(6 * HZ);
    }
    CHECK(count_calls("connect") == 3);
    CHECK(count_posted(QUAVER_BT_EV_FAILED) == 1);
    CHECK(dev(CAR)->link == QUAVER_BT_IDLE);
    CHECK(dev(AIRPODS)->link == QUAVER_BT_IDLE);   /* we asked: no retry */
}

TEST(disconnect_by_the_user_doesnt_reconnect)
{
    start(TWO);
    run_for(0);
    ev(QUAVER_BT_GAP_CONNECTED, AIRPODS, 0);
    reset_record();
    dm_disconnect(AIRPODS);
    CHECK(called("disconnect", AIRPODS));
    CHECK(dev(AIRPODS)->link == QUAVER_BT_DISCONNECTING);
    ev(QUAVER_BT_GAP_DISCONNECTED, AIRPODS, HCI_CONN_TIMEOUT); /* whatever reason */
    CHECK(count_posted(QUAVER_BT_EV_DISCONNECTED) == 1);
    run_for(60 * HZ);
    CHECK(count_calls("connect") == 0);
}

TEST(disconnect_between_tries_stops)
{
    start(TWO);
    run_for(0);
    ev(QUAVER_BT_GAP_CONNECT_FAILED, AIRPODS, HCI_PAGE_TIMEOUT);
    reset_record();
    dm_disconnect(AIRPODS);                     /* waiting 2 s */
    CHECK(dev(AIRPODS)->link == QUAVER_BT_IDLE);
    run_for(60 * HZ);
    CHECK(count_calls("connect") == 0);
}

TEST(forget)
{
    start(TWO);
    run_for(0);
    ev(QUAVER_BT_GAP_CONNECTED, AIRPODS, 0);
    reset_record();
    dm_forget(AIRPODS);
    CHECK(called("disconnect", AIRPODS));
    CHECK(called("remove-bond", AIRPODS));
    CHECK(dev(AIRPODS) == NULL);
    CHECK(!file_has("e5:01"));
    CHECK(file_has("Car Audio"));
    ev(QUAVER_BT_GAP_DISCONNECTED, AIRPODS, HCI_LOCAL_HOST);  /* late: ignored */
    CHECK(count_posted(QUAVER_BT_EV_DISCONNECTED) == 0);
}

TEST(storage_round_trip_and_odd_names)
{
    start("# a comment\nv1\n"
          "a1:b2:c3:d4:e5:01|a2dp,avrcp,|7|1765000000|Jo's | Pods\n"
          "garbage line\n"
          "a1:b2:c3:d4:e5:01|a2dp,|1|0|duplicate\n");
    CHECK(dm.n == 1);
    CHECK(!strcmp(dev(AIRPODS)->name, "Jo's | Pods"));
    CHECK(dev(AIRPODS)->profiles == (DM_A2DP | DM_AVRCP));
    CHECK(dev(AIRPODS)->when == 1765000000);
    dm.dirty = true;
    dm_stop();
    CHECK(file_has("a1:b2:c3:d4:e5:01|a2dp,avrcp,|7|1765000000|Jo's | Pods\n"));
    dm_start(&ops, now);
    CHECK(dm.n == 1 && dev(AIRPODS)->order == 7);
}

/* B-T16: AirPods' ear detection's flags: apple (the Device ID's vendor)
 * and noear (the setting off; on is the default, so it's not stored) */
TEST(ear_flags_round_trip)
{
    start("v1\n"
          "a1:b2:c3:d4:e5:01|a2dp,avrcp,apple,noear,|7|1765000000|AirPods Pro\n"
          "a1:b2:c3:d4:e5:02|a2dp,apple,|3|1764000000|Beats\n");
    CHECK(dm.n == 2);
    CHECK(dev(AIRPODS)->apple && dev(AIRPODS)->no_ear);
    CHECK(dev(AIRPODS)->profiles == (DM_A2DP | DM_AVRCP));
    CHECK(!dm_ear_pause(AIRPODS));
    CHECK(dev(CAR)->apple && !dev(CAR)->no_ear && dm_ear_pause(CAR));
    dm.dirty = true;
    dm_stop();
    CHECK(file_has("a1:b2:c3:d4:e5:01|a2dp,avrcp,apple,noear,|7|1765000000|AirPods Pro\n"));
    CHECK(file_has("a1:b2:c3:d4:e5:02|a2dp,apple,|3|1764000000|Beats\n"));
    dm_start(&ops, now);
    dm_set_ear_pause(AIRPODS, true);
    CHECK(dm.dirty && !dev(AIRPODS)->no_ear);
    dm_stop();
    CHECK(file_has("a1:b2:c3:d4:e5:01|a2dp,avrcp,apple,|7|"));
}

TEST(ear_flags_old_file_is_not_apple_and_pauses)
{
    start(TWO);
    CHECK(dm.n == 2);
    CHECK(!dev(AIRPODS)->apple && !dev(AIRPODS)->no_ear);
    CHECK(dm_ear_pause(AIRPODS));
    struct quaver_bt_device d[QUAVER_BT_DEVICES_MAX];
    int n = dm_list(d, QUAVER_BT_DEVICES_MAX);
    CHECK(n == 2);
    for (int i = 0; i < n; i++)
        CHECK(!d[i].apple && d[i].ear_pause);
}

TEST(ear_vendor_sets_apple_and_saves)
{
    start(TWO);
    run_for(0);
    dm.dirty = false;
    struct quaver_bt_gap_event e;
    memset(&e, 0, sizeof(e));
    e.kind = QUAVER_BT_GAP_VENDOR;
    memcpy(e.addr, AIRPODS, 6);
    e.apple = true;
    dm_event(&e, now);
    CHECK(dev(AIRPODS)->apple);
    CHECK(dm.dirty);
    dm.dirty = false;
    dm_event(&e, now);                          /* again: no change */
    CHECK(!dm.dirty);
    dm.dirty = true;                            /* the first one's */
    dm_stop();
    dm_start(&ops, now);
    CHECK(dev(AIRPODS)->apple);
    CHECK(!dev(CAR)->apple);
    /* a device found but not paired: remembered, saved once bonded */
    memcpy(e.addr, SONY, 6);
    dm_search(true);
    ev_found(SONY, "Beats Solo", -50);
    dm.dirty = false;
    dm_event(&e, now);
    CHECK(dev(SONY) && dev(SONY)->apple);
    CHECK(!dm.dirty);
}

TEST(ear_setting_unknown_address_does_nothing)
{
    start(TWO);
    dm.dirty = false;
    reset_record();
    dm_set_ear_pause(STRANGER, false);
    CHECK(!dm.dirty);
    CHECK(dev(STRANGER) == NULL);
    CHECK(dm_ear_pause(STRANGER));
    CHECK(!dev(AIRPODS)->no_ear && !dev(CAR)->no_ear);
}

TEST(storage_falls_back_to_the_temporary_file)
{
    start(NULL);
    char p[512];
    snprintf(p, sizeof(p), "%s/.quaver/bluetooth/devices.txt.tmp", dir);
    FILE *f = fopen(p, "w");
    fputs(TWO, f);
    fclose(f);
    dm.on = false;
    dm_start(&ops, now);
    CHECK(dm.n == 2);
}

TEST(no_file_no_paging)
{
    start(NULL);
    run_for(30 * HZ);
    CHECK(count_calls("connect") == 0);
    CHECK(connectable);
}

TEST(stop_frees_everything)
{
    start(TWO);
    dm_search(true);
    ev_found(JBL, "JBL", -50);
    dm_stop();
    CHECK(!dm.on && dm.n == 0 && dm.rc.idx < 0);
    struct quaver_bt_device list[16];
    CHECK(dm_list(list, 16) == 0);
    CHECK(dm_tick(now) == -1);
    ev(QUAVER_BT_GAP_CONNECTED, AIRPODS, 0);            /* after off: ignored */
    CHECK(dm.n == 0);
}

TEST(full_table_drops_the_weakest_stranger)
{
    start(TWO);
    dm_search(true);
    for (int i = 0; i < 20; i++)
    {
        uint8_t a[6] = { 0x10, 0, 0, 0, 0, (uint8_t)i };
        ev_found(a, "x", -100 + i);
    }
    CHECK(dm.n == QUAVER_BT_DEVICES_MAX);
    CHECK(dev(AIRPODS) && dev(CAR));            /* remembered ones stay */
    uint8_t weakest[6] = { 0x10, 0, 0, 0, 0, 0 };
    uint8_t strongest[6] = { 0x10, 0, 0, 0, 0, 19 };
    CHECK(!dev(weakest) && dev(strongest));
}

TEST(list_order)
{
    start(TWO);
    dm_search(true);
    ev_found(JBL, "JBL", -70);
    ev_found(STRANGER, "Speaker", -40);
    struct quaver_bt_device l[16];
    int n = dm_list(l, 16);
    CHECK(n == 4);
    CHECK(!strcmp(l[0].name, "AirPods Pro") && l[0].paired);
    CHECK(!strcmp(l[1].name, "Car Audio") && l[1].paired);
    CHECK(!strcmp(l[2].name, "Speaker") && !l[2].paired);
    CHECK(!strcmp(l[3].name, "JBL"));
    ev(QUAVER_BT_GAP_SEARCH_DONE, JBL, 0);
    CHECK(!dm.searching);
    dm_search(true);                            /* a new search: strangers go */
    CHECK(dm_list(l, 16) == 2);
}

TEST(search_waits_for_the_reconnect)
{
    start(TWO);
    run_for(0);                                 /* paging the AirPods */
    reset_record();
    dm_search(true);                            /* the screen opens */
    CHECK(dm.searching);                        /* shown as searching */
    CHECK(!called("discover", NULL));           /* but held back */
    ev(QUAVER_BT_GAP_CONNECTED, AIRPODS, 0);
    CHECK(called("discover", NULL));            /* now */
    /* closed while held: nothing to stop, nothing starts later */
    start(TWO);
    run_for(0);
    reset_record();
    dm_search(true);
    dm_search(false);
    CHECK(!called("discover-stop", NULL));
    ev(QUAVER_BT_GAP_CONNECTED, AIRPODS, 0);
    CHECK(!called("discover", NULL));
    /* given up: the search starts then */
    start(TWO);
    run_for(0);
    dm_search(true);
    reset_record();
    for (int t = 0; t < 3; t++)
        run_for(20 * HZ);
    CHECK(called("discover", NULL));
}

TEST(pairing_times_out)
{
    start(NULL);
    dm_search(true);
    ev_found(JBL, "JBL", -50);
    dm_pair(JBL, now);
    reset_record();
    run_for(DM_PAIR_MAX);
    CHECK(count_posted(QUAVER_BT_EV_FAILED) == 1);
    CHECK(dev(JBL)->link == QUAVER_BT_IDLE);
}

/* the stack waits for an answer to every question: one left on screen is
 * refused when its pairing ends another way */
TEST(an_open_question_is_always_answered)
{
    start(NULL);
    dm_search(true);
    ev_found(JBL, "JBL", -50);
    ev_found(SONY, "Sony", -55);
    dm_pair(JBL, now);
    ev_confirm_req(JBL, 1482913, false);
    reset_record();
    run_for(DM_PAIR_MAX);                       /* nobody answered */
    CHECK(called("ssp-no", JBL));
    CHECK(count_posted(QUAVER_BT_EV_FAILED) == 1);

    dm_pair(SONY, now);                         /* one pairing at a time */
    reset_record();
    dm_pair(JBL, now);
    CHECK(!called("connect", JBL));
    ev_confirm_req(JBL, 1482913, false);        /* so this one's unasked */
    CHECK(called("ssp-no", JBL));
    ev_confirm_req(SONY, 0, true);
    CHECK(called("ssp-yes", SONY));
    ev(QUAVER_BT_GAP_CONNECTED, SONY, 0);

    dm_pair(JBL, now);
    ev_confirm_req(JBL, 1482913, false);
    reset_record();
    dm_disconnect(JBL);                         /* the user cancels */
    CHECK(called("ssp-no", JBL));
    reset_record();
    dm_confirm(JBL, true);                      /* too late: nothing */
    CHECK(!called("ssp-yes", JBL));
}

/* --- the btsnoop log: its format, and that no key reaches it ------------ */

static bool all_zero(const uint8_t *p, int n)
{
    for (int i = 0; i < n; i++)
        if (p[i])
            return false;
    return true;
}

TEST(snoop_hides_link_keys_and_pins)
{
    uint8_t p[64];
    /* Link Key Request Reply: 0x040b, 22 bytes: address, key */
    memset(p, 0xaa, sizeof(p));
    p[0] = 0x0b; p[1] = 0x04; p[2] = 22;
    snoop_redact(H4_CMD, p, 3 + 22);
    CHECK(p[3] == 0xaa && p[8] == 0xaa);        /* the address stays */
    CHECK(all_zero(p + 9, 16));
    /* PIN Code Request Reply: 0x040d: address, length, PIN */
    memset(p, 0xaa, sizeof(p));
    p[0] = 0x0d; p[1] = 0x04; p[2] = 23;
    snoop_redact(H4_CMD, p, 3 + 23);
    CHECK(p[9] == 0xaa && all_zero(p + 10, 16));
    /* Write Stored Link Key: two keys */
    memset(p, 0xaa, sizeof(p));
    p[0] = 0x11; p[1] = 0x0c; p[2] = 45; p[3] = 2;
    snoop_redact(H4_CMD, p, 4 + 44);
    CHECK(all_zero(p + 10, 16) && all_zero(p + 32, 16));
    CHECK(p[26] == 0xaa && p[31] == 0xaa);      /* the second address */
    /* Link Key Notification event: address, key, type */
    memset(p, 0xaa, sizeof(p));
    p[0] = 0x18; p[1] = 23;
    snoop_redact(H4_EVT, p, 2 + 23);
    CHECK(all_zero(p + 8, 16) && p[24] == 0xaa);
    /* Return Link Keys: one */
    memset(p, 0xaa, sizeof(p));
    p[0] = 0x15; p[1] = 23; p[2] = 1;
    snoop_redact(H4_EVT, p, 3 + 22);
    CHECK(all_zero(p + 9, 16));
    /* short or other packets: untouched, no overrun */
    memset(p, 0xaa, sizeof(p));
    p[0] = 0x0b; p[1] = 0x04;
    snoop_redact(H4_CMD, p, 12);                /* cut short */
    CHECK(all_zero(p + 9, 3) && p[12] == 0xaa);
    memset(p, 0xaa, sizeof(p));
    p[0] = 0x03; p[1] = 0x0c; p[2] = 0;         /* HCI_Reset */
    snoop_redact(H4_CMD, p, 3);
    CHECK(p[0] == 0x03 && p[3] == 0xaa);
    memset(p, 0x18, sizeof(p));                 /* ACL data: never touched */
    snoop_redact(0x02, p, 30);
    CHECK(p[8] == 0x18);
}

TEST(snoop_format)
{
    uint8_t h[16], r[24];
    snoop_header(h);
    CHECK(!memcmp(h, "btsnoop\0\0\0\0\x01\0\0\x03\xea", 16));
    snoop_record(r, true, H4_CMD, 4, 0);        /* sent command */
    CHECK(r[3] == 4 && r[7] == 4 && r[11] == 2);
    CHECK(!memcmp(r + 16, "\x00\xdc\xdd\xb3\x0f\x2f\x80\x00", 8));
    snoop_record(r, false, H4_EVT, 7, 1000000);  /* received event, 1 s */
    CHECK(r[11] == 3);
    CHECK(!memcmp(r + 16, "\x00\xdc\xdd\xb3\x0f\x3e\xc2\x40", 8));
    snoop_record(r, false, 0x02, 9, 0);         /* received ACL */
    CHECK(r[11] == 1);
}

int main(int argc, char **argv)
{
    (void)argc;
    snprintf(dir, sizeof(dir), "%s", argv[1]);
    test_root = dir;
    char p[512];
    snprintf(p, sizeof(p), "%s/.quaver", dir);
    mkdir(p, 0777);
    snprintf(p, sizeof(p), "%s/.quaver/bluetooth", dir);
    mkdir(p, 0777);

    static const struct { const char *name; void (*fn)(void); } tests[] = {
#define T(x) { #x, x }
        T(power_on_pages_last_device_three_tries),
        T(power_on_gives_up_quietly_and_stays_connectable),
        T(link_loss_reconnects_from_one_second),
        T(lmp_timeout_and_profile_drop_reconnect_too),
        T(put_away_or_switched_off_doesnt_page),
        T(incoming_from_another_bonded_device_wins_the_reconnect),
        T(key_missing_stops_and_the_next_connect_pairs),
        T(pair_numeric_comparison),
        T(pair_refused_by_the_user),
        T(strangers_are_refused),
        T(user_connect_fails_with_one_toast),
        T(disconnect_by_the_user_doesnt_reconnect),
        T(disconnect_between_tries_stops),
        T(forget),
        T(storage_round_trip_and_odd_names),
        T(ear_flags_round_trip),
        T(ear_flags_old_file_is_not_apple_and_pauses),
        T(ear_vendor_sets_apple_and_saves),
        T(ear_setting_unknown_address_does_nothing),
        T(storage_falls_back_to_the_temporary_file),
        T(no_file_no_paging),
        T(stop_frees_everything),
        T(full_table_drops_the_weakest_stranger),
        T(list_order),
        T(search_waits_for_the_reconnect),
        T(pairing_times_out),
        T(an_open_question_is_always_answered),
        T(snoop_hides_link_keys_and_pins),
        T(snoop_format),
    };
    for (size_t i = 0; i < sizeof(tests) / sizeof(tests[0]); i++)
    {
        int before = failures;
        tests[i].fn();
        printf("%s %s\n", failures == before ? "ok  " : "FAIL", tests[i].name);
    }
    printf(failures ? "%d failure(s)\n" : "all passed\n", failures);
    return failures != 0;
}
