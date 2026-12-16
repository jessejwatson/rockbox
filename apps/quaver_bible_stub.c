/* TEMPORARY (B1-T69): stand-ins for Pam's B1-T68 quaver_bible_available()
 * and quaver_bible_open() until her branch is pushed; this file and its
 * declarations in quaver.h are dropped when B1-T69 is rebased onto it.
 * Bible "content" here is a /Bible folder. */
#include "config.h"
#include "dir.h"
#include "splash.h"
#include "root_menu.h"
#include "quaver.h"

bool quaver_bible_available(void)
{
    return dir_exists("/Bible");
}

int quaver_bible_open(void)
{
    splash(HZ * 3, "Bible (B1-T68 stub)");
    return GO_TO_PREVIOUS;
}
