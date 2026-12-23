# SPDX-License-Identifier: GPL-2.0-or-later
#             __________               __   ___.
#   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
#   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
#   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
#   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
#                     \/            \/     \/    \/            \/
#
# quaver (B-T03): Espressif's Bluedroid (ESP-IDF, Apache-2.0, see LICENSE
# and NOTICE here) and its Rockbox OS layer, as libbluedroid.a. Only in
# QUAVER_BLUETOOTH builds (tools/configure --quaver-bluetooth; included
# from apps/apps.make).

BLUEDROID_DIR := $(ROOTDIR)/lib/bluedroid
BLUEDROID_SRC := $(addprefix $(BLUEDROID_DIR)/,$(shell grep -v "^\#" $(BLUEDROID_DIR)/SOURCES))
BLUEDROID_OBJ := $(call c2obj, $(BLUEDROID_SRC))
BLUEDROIDLIB := $(BUILDDIR)/lib/libbluedroid.a

OTHER_SRC += $(BLUEDROID_SRC)
# before TLSF (its heap) and the firmware (the kernel) on the link line
# Bluedroid first; TLSF (port/heap.c) and libsetjmp (the OS layer ends a
# task with longjmp, port/freertos.c; empty in the sim, the host's) after
# the firmware: tlsf.o has a weak panicf for plugins, which ahead of
# libfirmware would stand in for Rockbox's and leave panic.c out
CORE_LIBS := $(BLUEDROIDLIB) $(CORE_LIBS) $(TLSFLIB) $(SETJMPLIB)

# every include directory of the import, as ESP-IDF's build gives them
BLUEDROID_IDF := $(BLUEDROID_DIR)/idf/components/bt
BLUEDROID_INC := -I$(BLUEDROID_DIR)/port/include \
    $(addprefix -I,$(shell find $(BLUEDROID_IDF) -type d -name include)) \
    -I$(BLUEDROID_IDF)/host/bluedroid/api/include/api \
    -I$(BLUEDROID_IDF)/common/api/include/api \
    -I$(BLUEDROID_IDF)/ble_profiles/common/include
# the POSIX headers the player's libc lacks (port/libc); the sim has the host's
ifndef APP_TYPE
BLUEDROID_INC := -I$(BLUEDROID_DIR)/port/libc $(BLUEDROID_INC)
endif

# Upstream code, unmodified: its own warnings are upstream's business
BLUEDROIDFLAGS = $(BLUEDROID_INC) -include qbt_prefix.h \
    $(filter-out -W -Wall -Wextra -Wundef -Wstrict-prototypes -Wimplicit-fallthrough%,$(CFLAGS)) \
    -w -fno-strict-aliasing

$(BUILDDIR)/lib/bluedroid/idf/%.o: $(BLUEDROID_DIR)/idf/%.c
	$(SILENT)mkdir -p $(dir $@)
	$(call PRINTS,CC $(subst $(ROOTDIR)/,,$<))$(CC) -c $< -o $@ $(BLUEDROIDFLAGS)

# quaver (B-T16): AirPods' AAP channel, ours but on Bluedroid's internal
# API (L2CAP, SDP, BTA): the stack's headers, Rockbox's warnings but the
# ones its headers can't pass
$(BUILDDIR)/lib/bluedroid/port/aap.o $(BUILDDIR)/lib/bluedroid/port/links.o: $(BUILDDIR)/lib/bluedroid/port/%.o: $(BLUEDROID_DIR)/port/%.c
	$(SILENT)mkdir -p $(dir $@)
	$(call PRINTS,CC $(subst $(ROOTDIR)/,,$<))$(CC) -c $< -o $@ \
	$(BLUEDROID_INC) -include qbt_prefix.h \
	$(filter-out -Wundef -Wstrict-prototypes,$(CFLAGS))

# the port is ours: Rockbox's flags and warnings
$(BUILDDIR)/lib/bluedroid/port/%.o: $(BLUEDROID_DIR)/port/%.c
	$(SILENT)mkdir -p $(dir $@)
	$(call PRINTS,CC $(subst $(ROOTDIR)/,,$<))$(CC) -c $< -o $@ \
	-I$(BLUEDROID_DIR)/port/include -I$(BLUEDROID_IDF)/host/bluedroid/api/include/api \
	$(CFLAGS)

$(BLUEDROIDLIB): $(BLUEDROID_OBJ)
	$(SILENT)$(shell rm -f $@)
	$(call PRINTS,AR $(@F))$(AR) rcs $@ $^ >/dev/null
