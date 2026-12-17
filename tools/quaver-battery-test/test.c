/* Host test for apps/quaver_battery.c (DB-T09), part 1: the decisions, on a
 * made-up battery. The numbers of the battery are guesses, not the H2's.
 * SPDX-License-Identifier: GPL-2.0-or-later */
#define QUAVER_BATTERY_HOST_TEST
#include "../../apps/quaver_battery.c"

#include <stdio.h>
#include <string.h>

static int fails;
#define CHECK(c) do { if (!(c)) { printf("FAIL %s:%d: %s\n", __FILE__, __LINE__, #c); fails++; } } while (0)

static struct qvbc_in in(int limit, int level)
{
    struct qvbc_in i = { .limit = limit, .plugged = true, .level = level, .mv = 3950 };
    return i;
}

/* A battery at pct for hours, charged at 450 mA of 1300 mAh while the
 * charger is on; its reading is `high` over while charging and comes down
 * over some minutes. */
struct night { int min, max, switches; double end; long shortest; };
static struct night night(double pct, int limit, double high, double drain, int hours, long briefing)
{
    struct qvbc b = { 0 };
    struct night n = { 100, 0, 0, 0, 1 << 30 };
    double over = 0;
    bool was = false;
    long last = -1;

    for (long t = 0; t < hours * 3600L; t += 5)
    {
        bool off = qvbc_off(&b);
        over += ((off ? 0 : high) - over) * 5 / 100.0; /* settles in minutes */
        pct += off ? -drain * 5 / 3600 : pct < 100 ? 450 / 1300.0 * 100 * 5 / 3600 : 0;
        struct qvbc_in i = in(limit, pct + over > 99 ? 99 : (int)(pct + over));
        i.charging = !off;
        i.lift = briefing && qvbc_lift(briefing - t, limit);
        qvbc_step(&b, t, &i);
        if (qvbc_off(&b) != was)
        {
            was = !was;
            n.switches++;
            if (last >= 0 && t - last < n.shortest && !i.lift)
                n.shortest = t - last;
            last = t;
        }
        if (t > 4 * 3600L && pct < n.min)
            n.min = (int)pct;
        if (pct > n.max)
            n.max = (int)pct;
    }
    n.end = pct;
    return n;
}

int main(void)
{
    struct qvbc b = { 0 };
    struct qvbc_in i;

    /* off, or unplugged: never touched */
    i = in(0, 95);
    CHECK(!qvbc_step(&b, 0, &i) && !qvbc_off(&b));
    i = in(80, 95); i.plugged = false;
    CHECK(!qvbc_step(&b, 0, &i) && !qvbc_off(&b));

    /* plugged in over the limit: paused, measured, held */
    i = in(80, 95); i.charging = true;
    CHECK(qvbc_step(&b, 0, &i) && b.state == QVBC_CHARGE);
    CHECK(qvbc_step(&b, 5, &i) && b.state == QVBC_SETTLE && qvbc_off(&b));
    i.charging = false;
    CHECK(!qvbc_step(&b, 5 + 599, &i) && b.state == QVBC_SETTLE);
    CHECK(qvbc_step(&b, 5 + 600, &i) && b.state == QVBC_HOLD && qvbc_off(&b));
    /* 76% holds, 75% charges again */
    i.level = 76; CHECK(!qvbc_step(&b, 5000, &i));
    i.level = 75; CHECK(qvbc_step(&b, 5001, &i) && b.state == QVBC_CHARGE);
    /* at once over the limit again (it charges): not for ten minutes */
    i.level = 85;
    CHECK(!qvbc_step(&b, 5002, &i) && !qvbc_step(&b, 5600, &i));
    CHECK(qvbc_step(&b, 5601, &i) && b.state == QVBC_SETTLE);
    /* settled under it: charge on */
    i.level = 77; CHECK(qvbc_step(&b, 6201, &i) && b.state == QVBC_CHARGE);

    /* whatever makes holding wrong ends it at once, paused or holding */
    for (int st = QVBC_SETTLE; st <= QVBC_HOLD; st++)
    {
        struct qvbc_in bad[] = { in(80, -1), in(80, 101), in(80, 29), in(80, 80), in(80, 80), in(80, 80),
                                 in(80, 80), in(80, 80), in(0, 80), in(80, 80) };
        bad[3].mv = -1; bad[4].mv = 2900; bad[5].mv = 4500; bad[6].mv = 3599;
        bad[7].lift = true; bad[9].plugged = false;
        for (unsigned k = 0; k < sizeof(bad) / sizeof(*bad); k++)
        {
            struct qvbc h = { st, 1000, true };
            CHECK(qvbc_step(&h, 1001, &bad[k]) && !qvbc_off(&h));
            /* and it stays so */
            CHECK(!qvbc_step(&h, 99999, &bad[k]) && !qvbc_off(&h));
        }
    }

    /* it goes on charging with the charger off: given up until unplugged */
    b = (struct qvbc){ QVBC_SETTLE, 0, true };
    i = in(80, 90); i.charging = true;
    CHECK(qvbc_step(&b, 600, &i) && b.state == QVBC_FAILED && !qvbc_off(&b));
    CHECK(!qvbc_step(&b, 99999, &i) && !qvbc_off(&b));
    i.plugged = false; CHECK(qvbc_step(&b, 100000, &i) && b.state == QVBC_IDLE);

    /* a cable that comes and goes doesn't make it switch faster */
    b = (struct qvbc){ 0 };
    int n = 0;
    for (long t = 0; t < 3600; t++)
    {
        bool was = qvbc_off(&b);
        i = in(80, 95); i.plugged = t % 7 != 0;
        qvbc_step(&b, t, &i);
        n += !was && qvbc_off(&b);
    }
    CHECK(n <= 6);

    /* the lead before a briefing, and the lift's end */
    CHECK(qvbc_lead(90) == 90 * 60 && qvbc_lead(80) == 90 * 60 && qvbc_lead(60) == 150 * 60);
    CHECK(!qvbc_lift(90 * 60 + 1, 80) && qvbc_lift(90 * 60, 80) && qvbc_lift(0, 80) &&
          qvbc_lift(-3599, 80) && !qvbc_lift(-3600, 80));

    /* nights: from low and high, readings up to 15% high, some drain */
    static const int limits[] = { 60, 70, 80, 90 };
    for (int l = 0; l < 4; l++)
        for (int high = 0; high <= 15; high += 5)
            for (int drain = 0; drain <= 3; drain++)
                for (int from = 20; from <= limits[l]; from += 20)
                {
                    struct night r = night(from, limits[l], high, drain, 12, 0);
                    if (r.min < limits[l] - 7 || r.max > limits[l] + 7 || r.shortest < 600 || r.switches > 40)
                    {
                        printf("FAIL limit %d, %d%% high, drain %d, from %d: %d..%d, %d switches, shortest %lds\n",
                               limits[l], high, drain, from, r.min, r.max, r.switches, r.shortest);
                        fails++;
                    }
                }
    struct night r = night(50, 80, 10, 1, 8, 8 * 3600L);
    printf("8 h from 50%%, limit 80, briefing at the end: %d switches, ends at %.0f%%\n", r.switches, r.end);
    CHECK(r.end > 99);
    for (int l = 0; l < 4; l++)
        CHECK(night(50, limits[l], 10, 1, 10, 10 * 3600L).end > 99);

    puts(fails ? "FAILED" : "all ok");
    return fails != 0;
}
