# Bluetooth: feasibility (B1-T88)

A study, no code. The question was whether Quaver can give the player reliable Bluetooth headphones (the user has
AirPods Pro), and whether stock HibyOS's trouble reconnecting is the firmware or the hardware.

**Short answer.** It's software. The chip in the hardware revision most players have (HW4) is a common Cypress part, and
a modern host stack on the same chip already reconnects on its own in two community Rockbox forks. Quaver can have it,
but it's a large job: a Bluetooth host stack, a UART HCI driver, the chip's firmware patch and a PCM route to the
radio. A licence question needs settling first. The practical way in is the existing Bluedroid port, ideally once it's
in upstream Rockbox, not a stack of our own.

## 1. The chip

| Revision | How to tell | Bluetooth | Wiring (`gpio-target.h`) |
| --- | --- | --- | --- |
| **HW4**: Eros Q V2.2, Hifiwalker H2 V1.9–V2.3, Surfans F20 V3.4 (the `erosq_2024` update file) | *System > Debug > Device data*: "Hardware Revision: 4" (AXP2101 PMU) | AzureWave **AW-NM372SM** module, **Cypress/Infineon CYW43438** (= BCM43438, Bluetooth part BCM4343A1; Wi-Fi unused) | UART0 H4 on PC10–PC13 with RTS/CTS; `BT_PWR` PC22, `BT_REG_ON` PC18, `HOST_WAKE_BT` PC19, `BT_WAKE_HOST` PC20 |
| **HW1–HW3** (older Eros Q, AXP192) | "Hardware Revision" 1–3 | Not confirmed. One community patchset says the HibyOS-era Eros Q brings up a **CSR8811**; the forks say these revisions "wire the chip differently" and don't support them | `BT_PWR` PC22, `BT_REG_ON` PC19, same UART0; no wake lines |

**CYW43438.** Bluetooth Classic (BR/EDR, EDR 2/3 Mbps) and LE, single antenna shared with Wi-Fi. Its datasheets say
Bluetooth 4.1 (early revisions) and 5.x (later ones). It's the chip in the Raspberry Pi 3B, Zero W and Pico W. Host
link: H4 over UART at 115200 baud at reset, switched to 3 Mbps with a vendor command, with hardware flow control.

**It needs a patch at every power-on.** The ROM firmware is patched over HCI: `HCI_Reset`, the vendor "download
minidriver" command, the patchram records from a `.hcd` file, then a reset into the patched firmware, a baud switch,
and the device address from the chip's OTP. Stock uses `BCM4343A1_001.002.009.0122.0538.hcd` (from the stock v2.2
image, `SYSTEM.UBI`).

**The patch's licence.** The stock blob comes with no licence, so shipping it inside Quaver's zip is a risk. There are
two ways round it:

1. Extract it from the user's own stock firmware at install. The companion would need to learn to read stock
   update images (it doesn't today); erosq-buildroot's `extract-stock-firmware.py` does exactly this.
2. Ship the Raspberry Pi build of the same chip's patch (`BCM43430A1.hcd`), which Debian and Raspberry Pi redistribute
   under Cypress's firmware EULA. It needs testing on this module (AzureWave's RF configuration may differ).

**HW1–3** would need their chip identified on a real unit first. A CSR8811 needs no patch, but needs PS-key
configuration (baud, BD address) and different bring-up.

## 2. What stock did, and why it struggled to reconnect

Stock is HibyOS (Linux). On HiBy's players the Bluetooth stack is **BlueZ** with D-Bus and an ALSA A2DP plugin
(bluez-alsa), behind HiBy's own daemon. Rockbox's bootloader stops `bluetoothd`, `bluealsa`, `bt-agent` and
`dbus-daemon` on the R3 Pro II, R1 and AP80 Max. The hosted Eros Q patchset describes **BlueZ 4** driven through the
vendor `sys_server`.

The likely causes of the reconnect trouble are all software:

- **No reconnect policy.** BlueZ 4 has no automatic reconnection: that came with BlueZ 5's policy plugin. Unless the
  vendor daemon retries, a dropped link stays dropped until the user reconnects by hand.
- **Headphones busy with a phone.** AirPods (and most earbuds) belong to one source at a time and are slow to answer
  a second one. A source that pages once, with the default 5 s page timeout, gives up. The community fork pages for
  10 s and tries three times, which "is usually enough to take them over".
- **AirPods' habits.** Taken out of the case, AirPods connect to the last *Apple* device they used. With a non-Apple
  source, the source has to page them, and keep paging for a while, or accept their connection when they come back.
  That works only if it stays connectable and keeps the link key.
- **An old stack on modern earbuds.** BlueZ 4 (about 2012) predates AVRCP absolute volume handling and several
  AVDTP fixes. That's no reason the radio couldn't reconnect, but it's a source of failed profile setup after the link
  is up.

**Evidence that it's not the radio.** The same HW4 chip with a current host stack (Bluedroid, in the community
forks) reconnects to the last headphones when Bluetooth is turned on, and earbuds reconnect themselves when taken out
of the case. That's tested with Galaxy Buds Pro, Bose QC45 and others. AirPods specifically are untested there.

## 3. What Quaver would need

Native Rockbox has no Bluetooth at all (the manual: "There is no support for Bluetooth"). The pieces:

| Piece | What | Notes |
| --- | --- | --- |
| UART HCI driver | X1000 UART0, H4 framing, RTS/CTS, DMA or interrupt RX, baud switch to 3 Mbps | New target code (`uart-x1000.c`, `hci-erosqnative.c` in the forks) |
| Chip bring-up | Power and `BT_REG_ON` sequencing, the `.hcd` patch download, reset, address | Per revision; HW4 only at first |
| Host stack | HCI, L2CAP, SDP, GAP (inquiry, paging, Secure Simple Pairing, bonding), AVDTP and A2DP source, AVCTP and AVRCP target (play/pause/next, absolute volume, track info), link-key storage | The bulk of the work. See the stacks below |
| SBC encoder | 44.1 kHz stereo, bitpool up to 53 (or "SBC XQ" dual channel about 450 kbps) | Comes with the stacks; a few per cent of the X1000's CPU |
| PCM route | The mixer's output into the encoder instead of the DAC: a Bluetooth `pcm_sink` (`firmware/export/pcm_sink.h`, `mixer_switch_sink()`) | Above the sink nothing changes: Quaver's mixer channels (the chime, mixes) and levels work as they are. The headphone amp can be powered down |
| UI and settings | Settings > Bluetooth (between Sound and About): on/off, devices (paired, then found), connect, forget, pairing confirmations; status for the skins | Quaver's own screens |
| Policies | Reconnect, page timeout and retries, auto-off when idle, pause on disconnect | What makes it reliable: see §4 |

**Stacks and licences** (Rockbox is GPLv2-or-later):

| Stack | Licence | Fit |
| --- | --- | --- |
| **Bluedroid, Espressif's port (ESP-IDF)** | Apache-2.0 | Already ported to Rockbox on this player (the forks below). Apache-2.0 is compatible with GPLv3, not GPLv2. Rockbox's "or later" lets the combined firmware be distributed under GPLv3, provided no file in the build is GPLv2-only (needs an audit). |
| Zephyr's host | Apache-2.0 | Same licence position. Built for Zephyr's kernel; A2DP and AVRCP support is newer and less proven than Bluedroid's. |
| AOSP Fluoride/Gabeldorsche | Apache-2.0 | Too big, and tied to Android. |
| BTstack (BlueKitchen) | Free only for non-commercial use | Not redistributable with Rockbox. Ruled out. |
| BlueZ | GPLv2+ (licence fine) | Needs Linux. Native Rockbox has no kernel to run it. |

**Prior art.** Two forks of native Rockbox already play to Bluetooth headphones on HW4, both built on a Bluedroid
(ESP-IDF v6.1) port to Rockbox, apparently by Skye, who added the HW4 Bluetooth pins upstream (`b5597a1c38`):

- **thiagoelg/h2-rockbox-bt:** A2DP SBC and SBC XQ, AVRCP absolute volume and buttons, reconnect to the last device,
  one device at a time.
- **BlackIsBlack/rockbox-h2-bluetooth:** the same, plus aptX, aptX HD and LDAC, in-ear detection, headphone battery,
  a 10 s page timeout with three tries, paired devices in `/.rockbox/bt_config.conf`, and HCI logs to a pcap file.

Neither repository has a licence file of its own, so reusing their code needs the authors' word, or their work landing
in upstream Rockbox.

**Budget.**
- **RAM:** the stack, its queues and the SBC encoder are a few hundred KB, the `.hcd` about 40 KB, out of 32 MB. It
  should be static or allocated at Bluetooth on, never during the boot database commit (B1-T81/T86).
- **CPU:** the X1000 (MIPS, 1 GHz) encodes SBC with room to spare. The forks run the stack's threads at real-time
  priority alongside playback.
- **Power:** an estimate, to be measured. The radio while connectable but idle costs a few mA; streaming costs about
  10–20 mA more, partly offset by powering the headphone amplifier down. Expect a noticeably shorter battery life while
  it's on, which is why the forks have *Auto Off When Idle* and off by default.

## 4. Effort, plan and risks

**Rough phases** (one developer, the forks as a reference):

1. **Bring-up and one device, about 3–4 weeks.** UART H4 driver, the patch load, the stack running, pair (SSP "Just
   Works" and numeric comparison), A2DP SBC to one device, the Bluetooth sink, and a minimal Settings > Bluetooth.
   Automatic reconnect is part of this phase, not later.
2. **Controls and polish, about 2–3 weeks.** AVRCP play/pause/next and absolute volume, several remembered devices,
   auto off when idle, the status in the skins, pause on disconnect, the patch from the user's stock image through
   the companion.
3. **Optional.** SBC XQ, aptX and LDAC (licences differ again: LDAC's encoder is Apache-2.0, aptX's open encoder too,
   but codec patents vary), and HW1–3 if their chip turns out workable.

**Reconnect, reliable by design:**
- keep link keys on the card, written safely (temp file and rename);
- stay connectable while on, so bonded headphones can connect themselves;
- on Bluetooth on, and after an unexpected disconnect, page the last device with a backoff (at once, then after 2, 5,
  10 and 30 s, then every minute for a while), each page with a long timeout (about 10 s);
- several tries when the device is busy with a phone;
- never drop the link key on a timeout, only when the device says the key is missing (then ask to pair again);
- allow role switch, and leave sniff to the headphones;
- a debug build that logs HCI to a pcap file, as the forks do, since that's how a reconnect problem gets diagnosed.

**Main risks:**
- **Licence.** Apache-2.0 code makes the firmware GPLv3 in practice. That needs an audit for GPLv2-only files and a
  decision. Using the forks' code needs their authors' agreement. The stock `.hcd` can't simply be redistributed.
- **The chip.** Vendor quirks in the patch load, baud switch and coexistence. HW4 is proven by the forks; HW1–3 are
  unknown.
- **No debugger.** Only logs and HCI captures on the card. Each test means a firmware build and a reboot.
- **AirPods.** Untested on these forks. Apple-specific behaviour (switching between Apple devices, ear detection,
  role and sniff handling) may need work, and only a real pair of AirPods can show it.
- **Upkeep.** A large third-party stack to keep in sync: the Rockbox port of Bluedroid is about 550 files, 12 MB of
  source. Upstream Rockbox taking the port
  would make this much smaller.

**Recommendation.** Don't write a stack. Check the user's hardware revision. Ask the forks' authors (and upstream
Rockbox) about the Bluedroid port's status and licence. Decide the GPLv3 question. Then build phase 1 on that port
with Quaver's UI and the reconnect policy above, and test it with the user's AirPods Pro before going further.

## 5. The Bluetooth sink (B-T04)

The first piece of phase 1, and the only one without the radio: the route from Rockbox's mixer to an encoder. It
builds only with `QUAVER_BLUETOOTH`, an extra define given at build time (`EXTRA_DEFINES`, as `tools/configure`
writes it in the build's `Makefile`). No config file sets it, so a normal build is unchanged. The A2DP side will
register SBC and the link; until then a stub stands in.

**Where it sits.** Rockbox already has sinks (`firmware/export/pcm_sink.h`): the DAC's (`builtin_pcm_sink`) and,
upstream, the iAP USB one. `mixer_switch_sink()` moves the mixer's output from one to another. Bluetooth is a third,
`PCM_SINK_BT` (`firmware/pcm_sink_bt.c`). Everything above the sink is unchanged, so all of it follows the sink:
playback, a mix's layers (`PCM_MIXER_CHAN_QUAVER`), the Pomodoro's chime and beeps (`PCM_MIXER_CHAN_BEEP`), and
their levels.

**The encoder hook** (`pcm_bt_set_encoder()`):

| | |
| --- | --- |
| `write(frames, count)` | 16-bit interleaved stereo at 44.1 kHz, after software volume. Called in the pacer's interrupt, so it should queue the frames, not block |
| `room()` | How many frames it can take now: the link's credits. Leave it `NULL` to take everything that's due |
| `started(playing)` | Optional. Playback to it started, or stopped (a gap follows) |

`pcm_bt_get_stats()` counts the frames sent, the silent ones, underruns, ticks held back and clock restarts.

**Paced by the link, not the I2S clock.** The DAC's sink is pulled by its DMA at the I2S clock; this one has no clock
of its own. A tick task (every 10 ms) works out from a microsecond clock (the X1000's OST; the simulator's monotonic
clock) how many frames are due since playback started. It sends that many, or as many as `room()` allows. The count
is exact (a whole second's frames move the start on), so there's no drift over any length of time, and tick jitter
only changes how many go in one tick.

- **Overrun** (the link takes less): what's held back stays due and goes on the next ticks. The mixer's own frame is
  the only buffer, so a short stall costs nothing. If the link falls more than 100 ms behind
  (`PCM_BT_MAX_DEBT`), the clock starts again from there instead of bursting. Nothing is dropped; playback was
  simply that much slower.
- **Underrun** (the mixer has nothing: playback stopped within a tick): the rest of the tick is silence, so the
  encoder always gets whole ticks, and the sink stops.
- **Format.** With the Eros Q's 24-bit software volume the buffers hold 32-bit samples. They're shifted and clipped
  to 16 bits for the encoder.

**Switching** (`quaver_bt_route(true/false)`, `apps/quaver_bt.c`, any thread). Playing, the switch stops the old
sink, swaps, and starts the new one from the frame the mixer has prepared. What the old sink hadn't played yet is the
gap, a frame or so (about 25 ms), and playback carries on from there. Stock's `pcm_switch_sink()` played one mixer
frame (23 ms) twice and skipped the next when the sink used software volume (pcm.c's start asks the mixer for the
same frame again). That's stock's switch path, and the iAP sink's too; `mixer_switch_sink()` now avoids it, but only
in `QUAVER_BLUETOOTH` builds. The channels' buffers are remade only when the rate changes. Bluetooth is 44.1 kHz
only for now, so a 48 kHz DAC rate means one remake.

**On disconnect** (`quaver_bt_disconnected()`, for the A2DP side): by default it pauses first, waits for the pause's
fade, then switches to the socket. `quaver_bt_set_disconnect_policy()` replaces the policy, for a setting later.

**The headphone amplifier** (Eros Q, `audiohw-erosqnative.c`): with Bluetooth as the sink it's muted (the stereo
switch), shut down, then powered off. Going back to the DAC, it's powered, unshut, then unmuted. That's
`audiohw_close()`'s and `audiohw_init()`'s order, so neither clicks. Back on the DAC, the amplifier is on before the
first frame plays.

**Volume.** The sink uses software volume, so the volume buttons work as they do now. On HW2 and later the ES9018K2M
DAC sets the volume itself (a hardware volume sink), and that isn't in the Bluetooth path. So while Bluetooth is the
sink, `audiohw_set_volume()` sends the volume to software volume whichever DAC is fitted, and without the line out's
fixed level. Back on the DAC it's set the usual way again. Absolute volume (AVRCP) can take over the buttons later.

### Tested in the simulator

A simulator built with `EXTRA_DEFINES=-DQUAVER_BLUETOOTH`, the stub encoder writing what it's given to a file, and
the DAC's output to SDL's disk audio driver. `/.quaver/bt-test.txt` sets the test (`apps/quaver_bt.c`): switches
every so many seconds (`cycle`) or at given times (`at`), a stalling link (`stall`), and a mix (`mix`). The music
was a test file whose samples count its frames, so every frame's place in the file can be read back.

- **Rate, 30 minutes on Bluetooth**, with the link stalling for 150 ms every minute: 44,100.0001 Hz over the
  whole run, each minute between 44,099.93 and 44,100.07; no underrun and no restart of the clock. Every one of
  the 82 million frames was the file's next one: nothing lost, repeated or silent. (A first run had restarts while
  two simulator builds ran on the same machine: the test's own writer fell behind, which the sink rightly took for
  a slow link.)
- **Switching while music plays**, every 10 or 20 s, both ways: each switch loses 23 to 32 ms, nothing is played
  twice, and playback goes on from where it was, on the DAC as on Bluetooth.
- **A mix** of four tones (FLAC and WAV, 16 and 24 bit), switching every 10 s: all four tones in every second of
  both outputs.
- **Pomodoro's chime**, switching every second over it: both notes, in order, with their decay carried on across
  the switches, and the music ducked 12 dB under it in both outputs.
- **The device build**: erosqnative with `-DQUAVER_BLUETOOTH` (a throwaway CI branch, `tools/quaver-build-defines`)
  compiles and links with no warning in these files. Normal builds don't include any of it.

## Sources

- This repository: `firmware/target/mips/ingenic_x1000/erosqnative/gpio-target.h`, `power-erosqnative.c`,
  `bootloader/hibyos_linux.c` (what HibyOS runs on HiBy players), `manual/getting_started/installation.tex`.
- [erosq-cfw/erosq-firmware](https://github.com/erosq-cfw/erosq-firmware): the module, the chip and the stock `.hcd`.
- [thiagoelg/h2-rockbox-bt](https://github.com/thiagoelg/h2-rockbox-bt) and
  [BlackIsBlack/rockbox-h2-bluetooth](https://github.com/BlackIsBlack/rockbox-h2-bluetooth) (`docs/BLUETOOTH`,
  `lib/bluedroid/README`): Bluetooth on native Rockbox, HW4.
- [Eyal-Elbaz/eros-q-rockbox-bt](https://github.com/Eyal-Elbaz/eros-q-rockbox-bt): the hosted Eros Q, the CSR8811
  and BlueZ 4 under HibyOS.
- Infineon CYW43438 datasheets and product page; Debian `bluez-firmware` copyright (the Cypress licence for
  `BCM43430A1.hcd`).
- [Apache's GPL compatibility page](https://apache.org/licenses/GPL-compatibility.html) and the FSF's licence list;
  BTstack's licence (BlueKitchen).
