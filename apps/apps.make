#             __________               __   ___.
#   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
#   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
#   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
#   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
#                     \/            \/     \/    \/            \/
#

INCLUDES += -I$(APPSDIR) $(patsubst %,-I$(APPSDIR)/%,$(subst :, ,$(APPEXTRA)))
SRC += $(call preprocess, $(APPSDIR)/SOURCES)

# apps/features.txt is a file that (is preprocessed and) lists named features
# based on defines in the config-*.h files. The named features will be passed
# to genlang and thus (translated) phrases can be used based on those names.
# button.h is included for the HAS_BUTTON_HOLD define.
#
# Kludge: depends on config.o which only depends on config-*.h to have config.h
# changes trigger a genlang re-run
#

ifneq (,$(USE_LTO))
$(BUILDDIR)/apps/features: PPCFLAGS += -DUSE_LTO
endif

$(BUILDDIR)/apps/features: $(APPSDIR)/features.txt  $(BUILDDIR)/firmware/common/config.o
	$(SILENT)mkdir -p $(BUILDDIR)/apps
	$(SILENT)mkdir -p $(BUILDDIR)/lang
	$(call PRINTS,PP $(<F))
	$(SILENT)$(CC) $(PPCFLAGS) \
                 -E -P -imacros "config.h" -imacros "button.h" -x c $< | \
		grep -v "^#" | grep -v "^ *$$" > $(BUILDDIR)/apps/features; \

$(BUILDDIR)/apps/genlang-features:  $(BUILDDIR)/apps/features
	$(call PRINTS,GEN $(subst $(BUILDDIR)/,,$@))tr \\n : < $< > $@

ASMDEFS_SRC += $(APPSDIR)/core_asmdefs.c

# quaver (B-T03): Bluetooth's host stack, only in QUAVER_BLUETOOTH builds
# (-DQUAVER_BLUETOOTH in EXTRA_DEFINES, as configure --quaver-bluetooth adds)
ifneq (,$(filter -DQUAVER_BLUETOOTH,$(EXTRA_DEFINES)))
include $(ROOTDIR)/lib/bluedroid/bluedroid.make
$(BUILDDIR)/apps/quaver_bt_stack.o $(BUILDDIR)/apps/quaver_bt_fakehci.o \
$(BUILDDIR)/apps/quaver_bt_test.o: \
    CFLAGS += -I$(BLUEDROID_DIR)/port/include -I$(BLUEDROID_IDF)/host/bluedroid/api/include/api
endif

# quaver (SM-T01): apps/quaver_mix.c builds the stock FLAC decoder in (it
# includes libffmpegFLAC/decoder.c, which wants codecs/lib), at the codec's -O2
$(BUILDDIR)/apps/quaver_mix.o: CFLAGS += -I$(ROOTDIR)/lib/rbcodec/codecs/lib -O2
