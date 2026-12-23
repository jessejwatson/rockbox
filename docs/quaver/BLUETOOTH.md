# Bluetooth: feasibility (B1-T88)

> **Ships in betas (B-T12).** Since B-T12, every beta is built with `QUAVER_BLUETOOTH`: *Settings → Bluetooth*, off
> until turned on, and `.rockbox/bluetooth/` (the `.hcd` and its licence) in the zip. Stables get it once the device
> test (B-T11) has passed. How it's switched on: RELEASING.md, "Bluetooth". For users: USING.md, "Bluetooth". This
> page is the design record, task by task.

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
- **Licence.** Apache-2.0 code makes the firmware GPLv3 in practice. Decided: the firmware is GPLv3 (B-T05,
  `LICENSING.md`). The audit found three GPLv2-only files in the core to replace and four plugins to stop
  shipping (B-T06). Using the forks' code needs their authors' agreement. The stock `.hcd` can't simply be redistributed.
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
- **Switching while music plays**, every 10 or 20 s, both ways: each switch loses 23 to 40 ms, nothing is played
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

## B-T01: bring-up (HW4)

The first step, before any host stack: our own transport to the controller, and a test that proves it answers.
Written from the HCI specification and the X1000's registers. Nothing is copied from the community forks, which have
no licence.

**Built with `QUAVER_BLUETOOTH`**, an `EXTRA_DEFINES` flag (the team's convention for all the Bluetooth work). Normal
builds don't have it, so none of this is in them. `tools/quaver-release.sh` adds it when `QUAVER_EXTRA_DEFINES` says so,
or when the branch has a `tools/quaver-build-defines` file, which only a `test/*` branch carries.

**Transport.** `firmware/export/bt_hci_transport.h` is the seam the host stack (Bluedroid, B-T03) sits on, its shape
agreed with Jim:

| Call | What |
| --- | --- |
| `bt_hci_open(ops)` | Power on, reset, the patch from `/.rockbox/bluetooth/BCM43430A1.hcd`, reset, baud switch. Then whole H4 packets go to `ops->recv` from an RX thread ("bt hci rx", never an interrupt), one per call |
| `bt_hci_close()` | Power off; the RX thread is stopped, so no callbacks come after it returns |
| `bt_hci_send(h4, len)` | One whole H4 packet, type byte first; blocks until it's out; safe from any thread |
| `bt_hci_can_send()` | False only while another send is in flight (`ops->can_send` is called when it's done) |
| `bt_hci_present()` | A supported controller is fitted |

For bring-up and tests, `bt_hci_open_ex()` takes options, a progress callback and the patch. Opened without `ops`,
there's no RX thread: `bt_hci_receive()` reads one whole packet and `bt_hci_command()` sends a command and waits for its
Command Complete or Status. `bt_hci_set_trace()` sees every packet in and out. The simulator gets a fake controller
behind the same header (Jim, B-T03).

Its implementation for HW4, `firmware/target/mips/ingenic_x1000/erosqnative/bt-erosqnative.c`:

- **UART:** UART0 through the upstream X1000 driver (`uart-x1000.c`: TX by DMA, RX by interrupt, RTS/CTS in hardware).
  A packet is read as its type byte, its header and then its length. While nobody reads, the chip waits on RTS, so
  nothing is lost.
- **Power:** `BT_REG_ON` low, `BT_PWR` high, 20 ms, `BT_REG_ON` high, 200 ms for the ROM to boot.
- **Patch:** `HCI_Reset`, then the vendor Download_Minidriver (0xFC2E), 50 ms, then the `.hcd`'s records sent as they
  are. Each record is a vendor command, Write_RAM (0xFC4C), answered with a Command Complete. The last is Launch_RAM
  (0xFC4E), after which the controller restarts into the patch at 115200 baud, 250 ms.
- **Baud:** `HCI_Reset` again, then the vendor Update_UART_Baud_Rate (0xFC18) to 3 Mbps, and a read of the local
  version at the new speed to check it.
- **Off:** `BT_REG_ON` and `BT_PWR` low, UART0 stopped and its clock gated, and its four pins set as inputs. They're
  inputs from boot too, so an idle-high TX line never feeds the unpowered chip. Nothing powers the radio until
  `bt_hci_open()`.
- **Revision check:** `bt_hci_present()` is true only on HW4 (the AXP2101 PMU).

**The patch** is the Raspberry Pi's `BCM43430A1.hcd`, for the same chip, unmodified, in `bluetooth/` with its Cypress
licence and a README (source, commit, SHA-256). The licence allows reproducing and distributing it in object code
"solely for use in connection with Cypress integrated circuit products", which the CYW43438 is. It's installed to
`/.rockbox/bluetooth/`, only by builds with `QUAVER_BLUETOOTH`: normal zips carry no Bluetooth files. If the Pi's patch doesn't suit this module, the fallback is the stock `.hcd`, extracted from
the user's own stock image by the companion.

**The test.** *System > Debug (Keep Out) > Bluetooth test*, listed only when `/.rockbox/bluetooth/test` exists, so
normal builds show nothing.
- It tries four ways to open the controller, in order, until one works, and says which:
  1. flow control, `BT_PWR`, 3 Mbps;
  2. the same at 115200;
  3. no flow control;
  4. no `BT_PWR`.
- It shows the HCI and LMP versions, the manufacturer (Broadcom is 0x000F), the address and the name.
- It runs a 5 s inquiry listing nearby devices with their signal strength and names.
- It powers the controller off.
- Every HCI packet, in and out, is logged in hex to `/.rockbox/bluetooth/test-log.txt`, with each step: on the player
  that log is the only window into what happened.

### Testing it on the player (HW4)

1. Check the hardware revision: *System > Debug (Keep Out) > Device data* must say "Hardware Revision: 4".
2. Install the test build: unzip `quaver-…-erosq.zip` from the `test/bt-bringup` branch's CI run (Actions → the run →
   Artifacts) to the card, as for any update, or with `quaver install --zip`. That branch is this one plus a
   `tools/quaver-build-defines` file with `-DQUAVER_BLUETOOTH`, so its build has the test; normal builds don't.
3. On the card, create an empty file `/.rockbox/bluetooth/test` (the folder is already there, with
   `BCM43430A1.hcd` in it).
4. On the player: *System > Debug (Keep Out) > Bluetooth test*. It takes about 10–15 s: messages show each step, then
   a list of results. Put a Bluetooth device (headphones in pairing mode, a phone with its Bluetooth screen open) near
   the player first, so the inquiry finds something.
5. Send back a photo of the results list, and the file `/.rockbox/bluetooth/test-log.txt`.

What to expect if it works:
- "Open (flow, BT_PWR, 3 Mbps): OK";
- HCI and LMP version 7 or more (4.1 or later);
- "Manufacturer 0x000f (Broadcom)";
- an address the same as stock's Bluetooth address;
- the devices nearby;
- "Powered off".

If the patch is the problem, the open fails at "patch". The log then shows which record was refused, and the next step
is the stock `.hcd`.

## B-T03: the host stack (Bluedroid)

**What.** Espressif's Bluedroid, from ESP-IDF v6.1.1 (the official repository, tag `v6.1.1`, commit
`051e4c4eb20346e043cdd47bc388fde75ff8af63`), Apache-2.0, in `lib/bluedroid/`. Built only with `QUAVER_BLUETOOTH`
(`tools/configure --quaver-bluetooth` adds just that flag); normal builds never read the directory.
- **Imported:** only what Classic audio needs, 327 files: the HCI host, L2CAP, SDP, GAP/BTM, AVDTP and A2DP source, AVCTP
  and AVRCP target, the SBC encoder, BTA/BTC with their GAP, A2DP and AVRCP profiles, and osi. No BLE, SMP, A2DP sink
  or SBC decoder.
- **Unmodified** except for the marked patches in `lib/bluedroid/patches/` (its README lists them): no osal table (only
  BLE profiles use it), A2DP source only, Just Works passed to the app (B-T07), and since then B-T10's, B-T13's and
  B-T14's (the AVRCP target's play status).
- **Re-importing:** `lib/bluedroid/import.sh` rebuilds `idf/` exactly from an ESP-IDF checkout. Its README explains how to
  move to a newer release.

**The OS layer** (`lib/bluedroid/port/`) stands in for FreeRTOS and ESP-IDF, so upstream compiles as it is.

| Upstream | Rockbox |
| --- | --- |
| FreeRTOS tasks | Rockbox threads. HCI, BTU and BTC land on priorities 8, 12 and 14: above the UI (16), below playback (5) and realtime. A task ends by returning from its thread, never `thread_exit()`, which leaked the simulator's thread contexts |
| semaphores, mutexes, queues | Rockbox semaphores and mutexes; queues as rings guarded by both |
| critical sections | `disable_irq_save()` |
| `esp_timer` (Bluedroid's alarms) | one "bt timer" thread with a deadline list |
| `malloc` and friends (renamed in every upstream file by `qbt_prefix.h`) | TLSF in one pinned buflib allocation |
| NVS (config and link keys) | files `/.quaver/bluetooth/<namespace>.<key>`, written to a temporary file and renamed |
| the controller's HCI driver | `bt_hci_transport.h` (B-T01's transport on the player, a fake controller in the sim) |
| `arpa/inet.h`, `sys/queue.h`, `sys/time.h`, `unistd.h` | small shims for the player's libc (`port/libc/`) |

**On and off** (`apps/quaver_bt_stack.c`, called by the Bluetooth API's `quaver_bt_power()` in `apps/quaver_bt.c`).
- `quaver_bt_stack_on()` makes one buflib allocation (the pool) and starts the timer. It then opens the controller
  (B-T01 loads the patch inside `bt_hci_open()`). Then Bluedroid's threads and init run over HCI. Finally GAP starts as
  "Quaver", then AVRCP controller (absolute volume) and target (the buttons), then A2DP source.
- **No callbacks.** ESP-IDF keeps one callback per profile, and each owner registers its own once `on()` has returned:
  GAP is B-T07's, which also sets the scan mode and security; A2DP, AVRCP and the source's data callback are B-T08's.
  Until B-T07 makes the player connectable, nothing can connect. Callbacks run on Bluedroid's BTC thread. The default link
  policy (BTA's) allows role switch, hold, sniff and park.
- `quaver_bt_stack_off()` undoes it all, waits for every thread to end, and frees the pool. **Nothing is allocated
  while Bluetooth is off.** If a thread doesn't end, the pool stays allocated rather than be freed under it.
- A2DP's init is asynchronous too: `on` waits (up to 10 s; 2 s was too short for the player's first on, beta 634) until it's done, so a connect right after `on`, such as
  B-T07's reconnect, isn't refused as too early (`ESP_ERR_INVALID_STATE`).
- Bluedroid's start-up (`controller.c`'s `start_up()`) sends its commands one at a time and waits for each. A real
  controller answers a command it doesn't know with a Command Status ("Unknown HCI Command"), which left that wait
  unfinished for ever, as did no answer at all: `on` never returned, with the power lock held, so `off` couldn't run
  either. Patch 0006 (B-T13) fails the command instead (no answer: after Bluedroid's 8 s command timeout): an optional
  one is logged ("start-up command 0x… : Command Status 0x01") and skipped. A required read (buffer size, version,
  address, supported commands) still stops Bluedroid with an assert, after logging its opcode and status. A command
  that fails with a Command Complete was already only logged. The sim's fake can answer one opcode either way, with the
  hook's `odd <hex opcode> unknown|silent|off`.
- Checked for B-T13 against a real Broadcom controller: Bluedroid sends no Espressif vendor commands here (power
  control, encryption key size and coexistence are all compiled out, and their opcodes would mean something else to a
  Broadcom chip), and no LE commands (no BLE). A vendor event (0xFF) is only acted on for Espressif's subcode 3 (the
  peer used legacy authentication, for a link that exists), then passed to registered callbacks (none).
- A2DP's deinit is asynchronous: with a link up it closes it first, and with a connection being opened it waits for
  the page to end (up to B-T07's 10 s timeout). `off` waits for it, up to 12 s, before disabling Bluedroid. Disabling
  first left A2DP's static state behind, so the next `on` couldn't init A2DP, or ran its clean-up in the middle of the
  disable. Off therefore takes a few seconds when it lands during a reconnect, and about a quarter of a second
  otherwise.
- Bluedroid keeps a few allocations across a deinit, as ESP-IDF's heap outlives it. Ours doesn't, so `off` frees them
  while the pool is still open (`qbt_stack_release()`). One is the profile connect queue: A2DP's connects pass through
  it, and a stale queue in the next pool broke the second power cycle once the device manager had reconnected.
- `on` refuses (BUSY) while a database commit holds the memory (B1-T81/T86).

**Storage.** Bluedroid's config and the link keys live in `/.quaver/bluetooth/`, with a log in `log.txt`. Besides
Bluedroid's errors and warnings, `on` writes its own `quaver: on:` lines there, each with the milliseconds since it
started: `starting`, `controller ready`, `enabled`, `A2DP init took …`, and `on, pool peak …`. If it fails, it writes
`failed at <step>, error <code>` before it turns off: the error is an `esp_err_t`, or for `controller` the transport's
`BT_ERR_*`. The companion
never reads or syncs that folder: it touches only its own named files in `/.quaver/`. Link keys are secrets and stay on
the player.

**RAM.**

| What | Size | When |
| --- | --- | --- |
| Code and read-only data (Bluedroid 442 KB, TLSF, the glue) | 447 KB | always, in Bluetooth builds (code runs from RAM here) |
| Static data and bss | 16 KB | always, in Bluetooth builds |
| The pool, `POOL_SIZE` | 160 KB | only while on |
| … used after on | 54.5 KB, of which 44 KB is thread stacks | |
| … peak, on through off | 61 KB | |
| Nothing | 0 | while off |

Thread stacks (allocated from the pool), with the most each has used:

| Thread | Stack | Used (sim, 64-bit) |
| --- | --- | --- |
| BTC_TASK | 14 KB | 7.8 KB |
| BTU_TASK | 14 KB | 8.1 KB |
| hciT | 8 KB | 5.7 KB |
| bt timer | 8 KB | 5.9 KB |

These figures come from:
- **Static sizes:** the erosqnative link map, with the stack's entry points kept. Until `quaver_bt_power()` calls them,
  the player's link drops the stack as unused.
- **Pool and stacks:** measured in the simulator. Its threads run on these same stacks, at the same sizes
  (`firmware/asm/thread-unix.c`). Its 64-bit pointers and frames make every figure an upper bound for the 32-bit player.

The pool leaves room for a streaming connection's A2DP and L2CAP queues. Bluedroid starts no other threads. The figures
during streaming are to be measured on the player once a headphone connects.

**Testing it in the simulator.**
1. Configure with `../tools/configure --target=erosqnative --type=s --quaver-bluetooth`, build, `make install`.
2. Run the sim. Write `on`, `off` or `report` into `simdisk/.quaver/bt-stack-test.txt` (`apps/quaver_bt_test.c` checks it
   every second; started by `quaver_bt_init()`).
3. Read the result in `simdisk/.quaver/bt-stack-test.out`: the return code, the pool's used and peak bytes, and each thread's
   stack use.

The fake controller (`apps/quaver_bt_fakehci.c`) answers Bluedroid's init as a BCM4343A1 would (34 commands). With its
headphones off, a page (Create Connection) ends after 3 s with Page Timeout, as a real controller's does with the
headphones away, and Create Connection Cancel ends it at once. With them on (`quaver_bt_fake_headset()`, B-T10), a page
connects to a fake A2DP sink: authentication and encryption just succeed (no keys), and it answers L2CAP's signalling,
SDP (one A2DP sink record) and AVDTP (one SBC endpoint), refuses AVCTP, and counts and drops the media packets,
returning their ACL credits. So the sim tests init, on and off, off during a reconnect, and connecting, streaming and
off with a link up. Pairing, AVRCP and real audio need the player.

**The power-cycle test (B-T10).** In a sim built with `-DQUAVER_BLUETOOTH -DQUAVER_BT_SIM_STACK` (for B-T08's real
A2DP path), with a Sound in `/Sounds` (any 44.1 kHz WAV), write `cycles 50 <file>` to `/.quaver/bt-stack-test.txt`. Each
cycle turns the stack on, brings B-T08's side up, then: *idle*, holds a second; *connected*, connects to the fake
headphones; *streaming*, also plays the Sound until 100 media packets have arrived. It then brings B-T08's side down and
turns the stack off. A line for each goes to `bt-stack-test.out`, with on and off times, media packets, and whether the
pool is closed; then a summary. An off that hangs leaves no line. Off takes about a quarter of a second idle, and about
5 s with a link up: the link goes on L2CAP's idle timeout once A2DP has closed (on the player, B-T07's `devices_stop()`
disconnects first). Results for B-T10: 50 of 50, pool 0 after every off.

The sim frees a thread's context only when its function returns (`firmware/asm/thread-unix.c`). A thread that ends with
`thread_exit()` leaks one, and once they run out the next thread's context is written over the kernel's thread table.
Bluetooth threads that can end in the sim should return, as the stack's do. This was B-T09's "hang in disable after 2–4
cycles" in the sim: the power worker and the device manager's threads ended with `thread_exit()`.

The sim may be 64-bit, where Bluedroid's `(UINT32)` casts of pointers into timer params cut them short; patch 0005 and
`TIMER_PARAM_TYPE` (`port/include/qbt_prefix.h`) keep them whole. The player is 32-bit, so it is unaffected.

## B-T07: devices and reconnect

The part that makes Bluetooth reliable: pairing, the remembered devices, and the reconnect policy (§4), behind
B-T02's Settings → Bluetooth API. Built with `QUAVER_BLUETOOTH`; normal builds have none of it.

**The pieces:**

| File | What |
| --- | --- |
| `apps/quaver_bt_devices.c` | The device manager: a core state machine and its glue (a thread, the stack's events, the UI's calls under one mutex). Implements `quaver_bt_devices()`, `search()`, `connect()`, `disconnect()`, `forget()`, `pair()` and `confirm()`, and posts the UI's events |
| `apps/quaver_bt_gap.c` | The GAP side over Bluedroid (B-T03), on the player. It owns GAP: the callback, the scan mode, security (SSP, DisplayYesNo), the 10 s page timeout, inquiry with names, the SSP and PIN answers, and the bonds. It connects through A2DP (`quaver_bt_a2dp_connect()`, B-T08's), and turns A2DP's state and GAP's ACL and authentication events into the manager's events |
| `apps/quaver_bt_fakegap.c` | A simulated stack for the simulator (`QUAVER_BT_SIM_STACK`), so the real manager runs behind the screen |
| `apps/quaver_bt_snoop.c` | The debug log |
| `tools/quaver-bt-test/` | The core's tests, on the build machine (`./run.sh`): no Rockbox build, fake time, real files |

`quaver.h` defines `QUAVER_BT_STACK` when the real manager is in: always on the player, and in the simulator with
`QUAVER_BT_SIM_STACK`. Without it (the simulator by default), B-T02's fake stays.

The stack's lifecycle (Pam's `quaver_bt.c`, B-T04, B-T09) has one owner, `quaver_bt_power()`, for the
setting's toggle, start-up, USB, shutdown and low battery. It runs wherever `QUAVER_BT_STACK` is: the player, and
the simulator with `QUAVER_BT_SIM_STACK` (Bluedroid on the fake controller, the real manager, the fake GAP).
- **On:** `quaver_bt_power(true)` saves the setting and a short worker thread runs `quaver_bt_stack_on()`, B-T08's
  `quaver_bt_av_up()` (A2DP and AVRCP), then `quaver_bt_devices_start()`; only then is it ON and the sink usable.
  If the manager can't start (GAP won't register, no thread), the stack goes off again and it's OFF, no retry.
  A stack that's BUSY (a database commit holds the memory) is tried again every 5 s, for up to ten minutes, while
  it's still meant to be on. At start, `quaver_bt_init()` turns it on if the setting is on.
- **Off:** with the sound on Bluetooth, pause it and send it back to the socket (as a disconnect does);
  `quaver_bt_devices_stop()` (no search, not connectable, every link's A2DP disconnected and waited for, up to 3 s);
  then `quaver_bt_av_down()`. That order matters (B-T21): after `av_down()` the disconnect isn't sent, and the
  manager waited its 3 s for nothing. `quaver_bt_stack_off()` (the stack's threads ended, its memory and the
  transport closed) drops any ACL link still up before Bluedroid's disable (`lib/bluedroid/port/links.c`): an ACL
  outlives its last channel by L2CAP's 4 s idle timeout, and a disable with a link up waits 5 s, then up to 1.5 s
  more. The drop is waited for 1 s at most, and `log.txt` says `quaver: off: N link(s) dropped: gone|still up after
  N ms`. Nothing is left running or allocated. The screen shows turning on or off meanwhile.
  - *Timings (sim, B-T21):* shutdown with headphones connected was 7.6 s (6.5 s in the disable) and ~10 s on the
    player (3 s more in the manager); now 1.15 s, the same as with Bluetooth off (0.85 s) or on and idle (1.16 s).
  - *The controller quiet before the host goes (B-T23):* after the disable, `qbt_hci_quiet()` closes the transport
    (its RX thread ended, waiting out a packet being handed on, and the controller powered down) before
    `esp_bluedroid_deinit()`; the driver is detached after deinit, as ESP-IDF requires. Before, our RX thread handed
    on whatever the controller still sent (connected AirPods talk until the end) after deinit had freed the HCI
    layer's receive queue: `bt assert list.c:53` (`hci_upstream_data_handler()`), a PANIC a few seconds after the
    toggle, while the off ran. The sim's `toggle <n> chatter` test reproduces it without the fix, every time.
  - *Threads that don't end (B-T23):* a Bluedroid task that misses osi's 1 s join at off keeps running on queues
    Bluedroid then frees; the port keeps its slot and the pool (nothing goes back to Rockbox), `log.txt` says
    `quaver: off: thread <name> didn't end`, and Bluetooth won't come on again until it has ended. A task's slot is
    claimed before anything can block, so two tasks never share one.
- **USB, shutdown, low battery:** all go through `system_flush()` in `apps/misc.c`, which calls
  `quaver_bt_suspend()`: off there and then, on the caller's thread (a turn on in progress is cancelled), the setting
  kept. `system_restore()` (after USB) calls `quaver_bt_resume()`, on again if it's set. Rockbox has no event for
  shutdown, and `SYS_EVENT_USB_INSERTED` comes on the USB thread, so the flush is the one place for all three.
- **Threads:** Bluetooth on adds Bluedroid's four (`BTU_TASK`, `BTC_TASK`, `hciT`, `bt timer`) and the manager's,
  and the worker while a change runs. Rockbox's 16 are nearly all used, so `erosqnative.h` gives
  `TARGET_EXTRA_THREADS 8` with `QUAVER_BLUETOOTH`; without them Bluedroid's start fails ("Start HCI Host Layer
  Failure").
- **Testing in the sim:** `/.quaver/bt-test.txt` with `power <on_s> <off_s>` cycles it, and `usb <every_s>` suspends
  and resumes; each change goes to `/.quaver/bt-stats.txt` with the stack's report (threads, pool).

**From Bluedroid's events to the manager's:**
- *Connected* means A2DP open.
- A failure's or a drop's HCI reason comes from GAP's ACL events. `esp_bt_status_t` keeps an HCI code as
  `0x100 | code`, so a page timeout (0x04), a supervision timeout (0x08), headphones put away (0x13) and the rest
  survive.
- Authentication failing on a bonded device means *key missing*. Bluedroid has already dropped the bond itself.
- When A2DP goes down, the event waits up to 600 ms for its ACL reason. With none, A2DP dropped alone (reason 0); or,
  for a connect that never opened, it counts as a page timeout.
- **Just Works:** upstream Bluedroid accepts it inside the stack without telling the app. B-T07's patch
  (`lib/bluedroid/patches/0003-just-works-to-app.patch`) forwards it, flagged, so a pairing nobody asked for is refused.
- **Legacy PIN** (headphones from before Bluetooth 2.1) is answered "0000", for the user's own pairing only.
- **Every question gets an answer.** Bluedroid waits for one per confirm, PIN or passkey request, and a pairing with
  none hangs until the controller gives up. So strangers are refused at once, passkey entry is refused, and a
  comparison left on screen is refused when its pairing times out or is cancelled.
- **A2DP's side is B-T08's** (`apps/quaver_bt_av.c`, DESIGN.md, *Bluetooth: the binding*). The manager's connect
  and disconnect go there. It reports every A2DP connection's change back, including the headphones' own, and a
  connect the stack refuses outright is reported as down at once. B-T07's stand-in for it is gone.

**The reconnect policy:**
- **Bluetooth on:** page the last-connected device. It gets three tries: at once, then 2 s and 5 s after a failure. Each
  page lasts up to 10 s. A try with no answer in 15 s counts as failed and is cancelled. Then the player stays
  connectable (page scan on, inquiry scan off), so headphones taken out of their case connect in themselves.
- **A link lost:** a supervision or LMP timeout, or A2DP dropped with the link still up. Then the same three tries, from
  1 s. Not when the other side ended it on purpose (0x13, put in the case or switched to a phone; 0x15, powered off),
  and not when we did.
- **Incoming:** a remembered device that connects in is accepted. If it connects during a reconnect to another device,
  it wins and the reconnect stops.
- **One device at a time:** connecting one disconnects the other.
- **Keys:** never dropped on a timeout. Only when the device says it has lost ours (*key missing*, or an
  authentication failure with a key) are the tries stopped. The device is then marked to pair again (`rekey`), and the
  next Connect pairs it, with no Forget needed.
- **Strangers:** a pairing nobody asked for here is refused, even from a remembered device. A connection from a device
  that isn't remembered is ended.
- **Toasts:** *Connected* and *Disconnected* always; *Couldn't connect* only for a connect the user asked for.
- **The search waits for a reconnect:** an inquiry slows paging down. While a connect is being tried, a search is held
  back (the screen still says searching), and it starts when the connect is done. Pairing stops a search.
- **AirPods:** nothing Apple-specific. They pair with Just Works, and they connect in when taken out of the case,
  because the player stays connectable and keeps the key. Role switch and sniff are left to the stack's link policy:
  both must be allowed (B-T03).

**Pairing:** Secure Simple Pairing with the IO capability DisplayYesNo:
- **Numeric comparison** (a device with a screen) asks *Does … show 482 913?*. Yes pairs and connects.
- **Just Works** (headphones) is accepted without a question, but only for a pairing the user started here.
- A pairing that never finishes gives up after 60 s.

**Remembered devices:** `/.quaver/bluetooth/devices.txt`. The format is `v1`, then one line a device:
`address|profiles|order|time|name`. The profiles are `a2dp,avrcp,`, plus `rekey,` when the device must pair again. The
order is the last connection (the highest connected last) and the time is when that was. The file is written safely:
a temporary file, then a rename. If a save is cut short, the temporary file is read instead. It holds no keys: the link
keys are the stack's (Bluedroid's config, beside it in `/.quaver/bluetooth/`). The companion copies nothing from
`/.quaver/bluetooth/`, and the logs never show a key.

**The debug log**, for a reconnect problem on the user's player. Create an empty file `/.rockbox/bluetooth/debug`.
Then each time Bluetooth turns on:
- `/.rockbox/bluetooth/hci.btsnoop` gets every HCI packet. It's btsnoop format, so Wireshark opens it; the previous
  one is kept as `hci-old.btsnoop`, and the cap is 8 MB.
- `/.rockbox/bluetooth/devices-log.txt` gets the manager's own lines ("connect …: try 2", "disconnected … (0x08)"),
  with the time, up to 256 KB.

Link keys and PINs are zeroed in the copy that's logged: Link Key Request Reply, PIN Code Request Reply, Write Stored
Link Key, Link Key Notification and Return Link Keys. Packets go into a 64 KB ring buffer, allocated only while the
log runs, and the manager's thread writes them out once a second, so the transport's RX thread never waits on the card.

**When turning on fails (B-T13).** The first device test (beta 634, HW4) showed *Turning on…*, then Off, with no reason.
The step was only in `logf`, which isn't built into player builds, and the HCI log started only once the stack was up.
Now:
- Every on writes to `/.quaver/bluetooth/log.txt` (Bluedroid's log), debug file or not. A line like
  `quaver: turning on`, then `quaver: on, in 1840 ms`, or `quaver: on failed at patch, code -4, after 2310 ms`, each with
  the date and time. The file starts again past 512 KB, the last one kept as `log-old.txt`.
- The screen shows *Bluetooth couldn't start (patch)*. The step is one of: `hardware`, `patch file`, `power on`,
  `reset`, `patch`, `baud`, `version`, `rx thread` (the controller's), or `memory`, `init`, `enable`, `gap`, `avrcp`,
  `a2dp`, `a2dp init`, `devices`, `database update` (after it). If it failed at boot, the toast shows when
  *Settings → Bluetooth* is next opened.
- The setting goes back to Off. The screen and the setting agree, and a player whose Bluetooth can't start doesn't
  retry at every boot; turning it on again is the retry. USB or shutdown during a wait keeps the setting.
- With the debug file:
  - the controller's steps go to `log.txt` too (`controller: power on`, `controller: patch: writing`, `patch file: 30049
    bytes`, `patch: N records`, `version: hci … at 3000000 baud`, and a refused patch record with its opcode
    and status);
  - `hci.btsnoop` starts before the stack, so it has the patch download and Bluedroid's init, and it stops after the
    stack has stopped.
- In the sim, an empty `/.rockbox/bluetooth/fake-fail` makes the fake controller refuse the patch, to see all of this.

**The HW4 bring-up, reviewed (B-T13).** The user can't test for now, so the first device result was answered with a
fix, not only diagnostics. B-T01's assumptions were checked against the X1000's registers and the original firmware's
power sequence. The working community fork follows that sequence; it was read, not copied.

| What | Finding | Now |
| --- | --- | --- |
| Power worker's stack | `DEFAULT_STACK_SIZE + 4 KB`: **5 KB on MIPS** (1 KB default), about 33 KB in the sim. It runs Bluedroid's init and enable, A2DP and AVRCP set-up and the controller's open; its sim peak is 7.6 KB | 16 KB (Pam's find) |
| Device manager's stack | The same 5 KB on MIPS; sim peak 7.5 KB | 16 KB |
| 32.768 kHz sleep clock (the chip's LPO input) | **Never driven.** The original firmware selects the 32.768 kHz oscillator as the CPM's RTC clock (`CPM_OPCR.ERCS`) and outputs it on PB26 (function 0) to the module. The RTC itself counts from the oscillator either way (`rtc_ingenic.c`'s divider is 32768), so nothing else changes | On while Bluetooth is on; `ERCS` restored after |
| `HOST_WAKE_BT` (PC19, BT_WAKE) | **Left low.** The original firmware holds it high while on, so the controller never puts its UART to sleep | High while on |
| `BT_PWR` (PC22) | Driven high; the original firmware never touches it on HW4 | Left low; high only as a fallback |
| `BT_REG_ON` (PC18) | Fine: an output from boot (`gpio_init_hw4()`), active high | Unchanged; the UART is now set up before it, as the original firmware does |
| UART0 pins | Fine: PC10–13, function 0, RXD/TXD/CTS/RTS | Unchanged |
| Divisors (24 MHz EXCLK) | Fine: 115200 is +0.16%; 1.5, 2, 3 and 4 Mbaud are exact. Any other rate (921600) **panics** in `uart_set_baud()` | The fallback rate is 2 Mbaud, never 921600 |
| RTS/CTS | Fine: hardware flow control (`UMCR.FCM`) | Unchanged |
| `.hcd` | `BCM43430A1.hcd` is the build for the BCM4343A1 (LMP subversion 0x2209) that the CYW43438 reports. Stock's `BCM4343A1_001.002.009.0122.0538.hcd` is for the same part; only AzureWave's RF settings could differ | Unchanged; a refused patch now falls back to the ROM firmware |

**Start-up now tries again before it gives up** (`bt_hci_open()`, up to six tries, each from power-off):
1. As the original firmware powers it: the sleep clock, BT_WAKE high, BT_PWR low, a 200 ms boot, up to three
   `HCI_Reset`s, the patch at 115200, then 3 Mbaud.
2. No answer to the reset: a 1 s boot with BT_PWR high; then both ways again without the sleep clock.
3. The patch refused, or no answer after it: the ROM's firmware, unpatched.
4. The switch to 3 Mbaud or the version read after it fails: 2 Mbaud, then 115200. At 115200 it connects, but likely
   can't stream; the log says so.

`log.txt` always gets one line saying what each try did, for example `controller: try 1: reset: -2; try 2: open: 0;
patched, 3000000 baud, sleep clock on, BT_PWR high`. With the debug file, it also gets each try's settings and steps.

**Bluedroid's threads** (sim peaks, connected; MIPS32 uses less than the sim's 64-bit build): BTC 14 KB (7.6 KB used),
BTU 14 KB (7.9 KB), hciT 8 KB (5.6 KB), bt timer 8 KB (5.8 KB). The transport's RX thread has 8 KB and runs only
Bluedroid's receive hand-off. There's no separate A2DP media task: the source's encoding runs on BTC.

**Tested:**
- **`tools/quaver-bt-test/run.sh`**, 24 tests, built with AddressSanitizer and UBSan:
  - power-on paging with the back-off, and giving up quietly while staying connectable;
  - link loss (supervision and LMP timeouts, a profile drop) and the reasons that mustn't page;
  - an incoming device winning a reconnect;
  - key missing and pairing again;
  - numeric comparison, Just Works, refusals and the pairing timeout;
  - one device at a time; disconnect and forget;
  - the file: round trip, odd names, the temporary-file fallback;
  - the table filling up; the list's order; the search held for a reconnect;
  - the btsnoop format and its redaction.

  Each test was checked to fail on a broken core.
- **In the simulator** (`-DQUAVER_BLUETOOTH -DQUAVER_BT_SIM_STACK`), with the real manager behind the screen and the
  simulated stack:
  - the search found five devices;
  - JBL Flip 5 paired with numeric comparison, then connected and was saved;
  - Sony WH-1000XM4 paired with Just Works without a question, after JBL was disconnected first;
  - Bluetooth off and on reconnected the last device;
  - AirPods, busy with a phone, timed out on try 1 and connected on try 2;
  - their link lost (0x08) 90 s later was reconnected the same way, without the user.
- **On the player:** builds with `QUAVER_BLUETOOTH` (Bluedroid and `quaver_bt_gap.c` linked, B-T02's fake out), but
  untested: the user can't test Bluetooth for now.

## B-T14: the headphones' Play after a pause

**The bug.** On the beta after #231 (HW4, AirPods Pro), the AirPods could pause but never resume: their stem, and
putting one back in the ear, did nothing after a pause.

**The cause.** The AirPods never heard our play status, so they went by the A2DP stream, and the stream ran on after a
pause.
- ESP-IDF v6.1.1's AVRCP target allows one notification, volume change (`cs_rn_allowed_evt = 0x2000` in
  `btc_avrc.c`). `esp_avrc_tg_set_rn_evt_cap()` refused B-T08's play status and track change
  (`ESP_ERR_NOT_SUPPORTED`, unchecked), so the headphones were told we support none. `btc_avrc_tg_send_rn_rsp()`
  drops any other event's answer, and Get Play Status is rejected. The simulator's stand-in logged the answers as
  sent, so the sim tests passed anyway.
- With no play status, AirPods (as many headphones) take a started A2DP stream for playing. The button then sends
  Pause, and Play only once the stream is suspended.
- After a pause, the mixer pads 3 s of silence before the sink stops, and the stream suspended 3 s after that. For
  about 6 s the AirPods saw a stream, so their Play was a Pause, which a paused player ignores. Later presses then
  depended on timing.

**The fix.**
- **Play status reaches the headphones** (`lib/bluedroid/patches/0007-avrc-tg-play-status.patch`). The target allows
  play status and track change (`0x2006`), and `btc_avrc_tg_send_rn_rsp()` fills in their answers. B-T08's answers
  then go out as written: *interim* when the headphones register, *changed* within 200 ms of the player's change.
  Get Play Status is still rejected (it would need a new callback); headphones register for the notification instead.
- **The stream follows the player** (`apps/quaver_bt_a2dp.c`). When the player has been paused or stopped for 0.5 s
  and only silence is queued, the stream suspends: about 1 s after the press, the fade included. While it's held,
  the mixer's padding is dropped as it comes, so the sink runs on to its idle stop, and any other sound (a voice
  prompt) starts the stream again. Within ±4 counts (−78 dBFS) is silence: the sink's padding comes out as −1s.
- Play, from the headphones or the player, unpauses, and the stream starts within 200 ms of the sink playing, as
  before. A pause and Play within half a second never suspend.
- `quaver_bt_av_up()` checks the notifications are accepted (`logf` if not), so a re-import that loses the patch shows
  in a logf build.
- With both, headphones that go by play status and those that go by the stream see the same thing.

**Tested in the simulator** (`-DQUAVER_BLUETOOTH`, the stand-in), with injected AVRCP keys:

| Injected | Then |
| --- | --- |
| Pause while playing | paused; `media_ctrl suspend` 0.95 s later; the status registered after it is *paused* |
| Play, stream suspended | resumed; *changed: playing*; `media_ctrl start` 0.32 s after the key |
| Pause, then Play 0.25 s later | *changed: paused*, resumed, no suspend |
| Pause for 10 s, then Play | one suspend, resumed, stream started |

The rate stayed at 44,099.9 Hz with 0 short reads.

With the real stack in the sim (`-DQUAVER_BT_SIM_STACK`), `esp_avrc_tg_set_rn_evt_cap()` returned
`ESP_ERR_NOT_SUPPORTED` (0x106) without patch 0007 and `ESP_OK` with it. The fake controller has no AVRCP peer, so
the answers on the air need the player: a `hci.btsnoop` (debug file) shows them as AVRCP *interim* and *changed*
responses to Register Notification, event 0x01.

## B-T15: pausing when an AirPod leaves the ear (study)

**The question.** Can taking an AirPod out pause Quaver, as it does on an iPhone? Today it doesn't (HW4, AirPods Pro).
This is a study only. Nothing is built yet.

Labels used below: **measured** is from our build or code; **sourced** is from the public documents linked at the
end; **estimate** is a guess to check.

### 1. What AirPods send over Classic Bluetooth

- **Nothing standard tells us (sourced, and the user's test agrees).** On non-Apple hosts, ear detection doesn't pause
  without a companion app. Android guides say so, and LibrePods and CAPod exist for that reason. No source reports an
  AVRCP Pause passthrough or an AVDTP Suspend from AirPods when a bud comes out. AirPods also don't use AVRCP vendor
  commands for it. Now that B-T14 sends our play status, it's worth one capture to be sure (see *What the user would
  test*), but nothing suggests that changes it.
- **Apple's own protocol carries it (sourced).** AirPods speak AAP (the Apple Accessory Protocol) on an L2CAP channel,
  PSM `0x1001`. The protocol is documented from reverse engineering by tyalie's *AAP-Protocol-Definition* and
  LibrePods' *AAP Definitions* (AirPods Pro 2, firmware 7A305):
  - The host opens the channel and sends a **handshake**. Without it, AirPods ignore everything else.
  - The host **requests notifications** (`04 00 04 00 0F 00 FF FF FF FF`). AirPods then send battery and noise-control
    packets, and **ear detection**: `04 00 04 00 06 00 <primary> <secondary>`, with each pod `00` in the ear, `01`
    out, `02` in the case. It's sent on every change. When the primary pod comes out, the other becomes primary and
    the packet is sent again.
  - LibrePods lists ear detection as working on Linux and Android, without Apple's vendor ID (only the features it
    marks need that).
- **It depends on the host, not on Apple's devices (sourced).** No Apple pairing and no authentication are involved:
  just the handshake and the notification request. Two caveats:
  - The documents are tested on AirPods Pro 2. Other models are listed as "should work" for ear detection and battery.
  - One LibrePods report (issue #973) saw no ear-detection packets after the first batch on one setup. Firmware may
    matter.
- **Why Android needs root for it (sourced), and why we don't.** Android's stack (Fluoride) rejects AirPods' L2CAP
  channel set-up. Google's issue 371713238 tracks it, and the fix is due in Android 17. Bluedroid is Fluoride's
  ancestor, so **our L2CAP may refuse the same set-up**. Unlike an Android app, though, we own the stack: a marked
  patch like 0001–0007 would fix it.
- **What we have (measured).** `l2c_api.c` and `l2c_fcr.c` (ERTM) are already built. `L2CA_Register()`,
  `L2CA_ConnectReq()`/`L2CA_ErtmConnectReq()` and `L2CA_DataWrite()` are there, with room for 8 L2CAP clients (SDP, AVDTP
  and AVCTP use a few). We would talk to L2CAP from the BTU thread directly: ESP-IDF's `esp_bt_l2cap` API needs its VFS layer,
  which we don't have.

### 2. The BLE route (the proximity advertisement)

- **What's in it (sourced).** AirPods advertise Apple manufacturer data (company `0x004C`), type `0x07`, *proximity
  pairing*. The paired-mode message has a status byte in the clear, with bits for *one or both in the ear*, *both in
  the ear*, *both in the case*, and which pod is left. The open decoders disagree on some states. The rest is
  encrypted.
- **Which AirPods (the hard part).** The advertisements come from a resolvable private address that changes. Only the
  pair's identity key (IRK) tells ours from someone else's in the same room. Apple devices get it over AAP. Without
  it, we'd be guessing from the model and the signal strength. A false pause from a stranger's AirPods on the bus is
  worse than no feature.
- **What it costs us (measured and estimated).**
  - BLE isn't built. `sdkconfig.h` has it off, and the GATT, SMP and BTA GATT sources aren't imported. Only their
    headers and `btm_ble*.c` are, compiled empty.
  - Turning it on means about 30–40 more upstream files (estimate). Code: Bluedroid is **498 KB** of code in the
    player build now (measured, `libbluedroid.a`, MIPS). BLE with GATT and SMP would add about **120–200 KB** of code
    (estimate) and **30–60 KB** to the 160 KB pool (estimate). That fits in 32 MB.
  - No new threads: BLE runs on the BTU and BTC threads.
  - Battery: a 2 % scan duty is about **0.2 mA** (estimate: ~10 mA receive, 30 ms every 1.28 s), small next to
    streaming.
  - Coexistence: the CYW43438 shares one radio between Classic and LE. A2DP SBC uses roughly a quarter of the slots,
    so a low-duty scan fits (estimate; needs a listen for dropouts on the player).
- **And it still needs AAP**, for the identity key, unless we accept guessing. So it's AAP plus BLE, not instead of
  AAP.

### 3. Legal and licence position

- Quaver is GPL (Rockbox: v2 or later). The protocol facts (packet bytes, field meanings) come from public reverse
  engineering done for interoperability, which the EU Software Directive (art. 6) and US law (DMCA §1201(f)) allow.
  Nothing is encrypted or authenticated on this path, so there's nothing to circumvent.
- **No code is copied.** LibrePods is GPLv3, and copying from it would pull Quaver's licence to v3. CAPod and Apple
  code aren't used either. We would write ours from the documented bytes and our own captures.
- Not legal advice. If the project wants certainty, that's a question for the user.

### 4. The fallback we already have (measured)

- **The link drops** (both buds in the case with the lid closed, out of range, switched off). The A2DP binding treats
  every disconnect as lost (`quaver_bt_av.c`), and `quaver_bt_disconnected()` pauses first (Pam's policy, default
  on), then goes back to the socket. So **"both in the case, lid closed" already pauses**, after the few seconds
  AirPods take to disconnect.
- **Both in the case, lid open**: they stay connected and nothing pauses. The same goes for both on the table.
- **The headphones suspend the stream**: today we start it again if playing (B-T08). Pausing on it instead would be
  cheap, but no source says AirPods suspend on removal. Only worth it if the capture shows they do.

### 5. Recommendation

**AAP over Classic L2CAP: pause when a bud leaves the ear, resume when it's back, if we paused it.** It's the only
reliable source, it identifies our AirPods by the link itself, it adds no radio time, and it also gives exact
battery levels for free.

- **Behaviour:**
  - Either bud out while playing: pause. Apple's default; one out of two is the common case.
  - Back in within a few minutes: resume, only if the pause was ours.
  - Both in the case: as now (the disconnect pauses).
  - A setting under *Settings → Bluetooth* (on by default), shown only for AirPods and Beats.
- **Cost (estimate):**
  - About 400–600 lines in a new `apps/quaver_bt_aap.c`: open PSM `0x1001` after A2DP connects to an Apple device
    (its device ID or name), send the handshake and the notification request, parse ear-detection packets, and post
    to the UI thread as the buttons do.
  - A sim stand-in with injected lines, as B-T08's.
  - Possibly one Bluedroid patch if L2CAP refuses AirPods' set-up.
  - About 2–4 KB of code, under 1 KB of RAM, no thread, no battery cost.
- **Estimate:** 3–4 days, plus a day if the L2CAP patch is needed. Then a device round with the user.
- **What the user would test (debug file on, so `hci.btsnoop` records):**
  - *Before building, now:* with B-T14's build, play, take one bud out, put it back, take both out, case with lid
    open, lid closed. The capture shows whether AirPods send anything standard on their own. If they send AVRCP
    Pause or AVDTP Suspend, a much smaller fix may do.
  - *After building:* the same steps, checking each pause and resume. The capture shows the L2CAP set-up and the
    AAP packets if it fails.
- **Not recommended:** BLE alone (it can't tell our AirPods from others without AAP), or BLE plus AAP (BLE adds
  100+ KB and radio time for what AAP already says).

**Sources:**
- [LibrePods README](https://github.com/librepods-org/librepods) (features, ear detection, root requirement);
  [AAP Definitions](https://github.com/librepods-org/librepods/blob/main/docs/AAP%20Definitions.md);
  [Android README](https://github.com/librepods-org/librepods/blob/main/android/README.md)
- [tyalie/AAP-Protocol-Defintion](https://github.com/tyalie/AAP-Protocol-Defintion)
- [LibrePods issue #973](https://github.com/librepods-org/librepods/issues/973) (no ear packets after the first batch)
- [airpods-notify: proximity protocol](https://github.com/fischejo/airpods-notify/blob/master/doc/proximity_protocol.md)
- [Android issue 371713238](https://issuetracker.google.com/issues/371713238), reported by
  [Android Authority](https://www.androidauthority.com/android-bug-breaking-airpods-app-3623860/)
- [Apple Developer Forums: AirPods 4 L2CAP](https://developer.apple.com/forums/thread/816622)
- [CAPod](https://github.com/d4rken-org/capod); [Online Tech Tips: AirPods with Android](https://www.online-tech-tips.com/smartphones/ott-explains-do-airpods-work-with-android/)

## B-T16: AirPods' ear detection over AAP

B-T15's recommendation, built. Take an AirPod out while something plays and Quaver pauses; put it back and it plays
on, if the pause was ours. It works for music, podcasts, Sounds and mixes (mix layers follow playback's pause); the
Pomodoro chime is a channel of its own and isn't touched.

**Which headphones.** Only Apple's: after A2DP connects (1 s later, so A2DP's and AVRCP's own SDP are done), Quaver
reads the headphones' SDP **Device ID** record. Vendor `0x004C` with Bluetooth SIG as its source is Apple (AirPods,
Beats). Anything else, or no record, gets no AAP channel at all, and nothing else changes. The result is kept in the
device manager (`apple,` in `devices.txt`), which shows the setting only for those.

**The channel** (`lib/bluedroid/port/aap.c`, ours, on Bluedroid's own L2CAP, SDP and BTM API, all on its BTU thread):
- L2CAP to PSM `0x1001`, registered outgoing-only (L2CAP gives a virtual PSM), **basic mode**, default MTU. Android's
  L2CAP sockets ask AirPods for ERTM, which is where they fail; Bluedroid's own basic-mode connect needs no patch.
- No security level of its own: the A2DP link is already authenticated and encrypted. The record is set before each
  connect, because L2CAP clears a virtual PSM's record when each channel on it ends. Bluedroid's security table got
  one more record for it (`port/include/sdkconfig.h`: upstream's sum, plus 1; without it, *Out of Service Records*).
- Once open: the handshake (`00 00 04 00 01 00 02 00 00 00 00 00 00 00 00 00`), then the notification request
  (`04 00 04 00 0F 00 FF FF FF FF`). The ear packet is `04 00 04 00 06 00 <primary> <secondary>`, each pod `00` in the
  ear, `01` out, `02` in the case. Other packets (battery, noise control) are ignored.
- Primary and secondary swap when the primary is taken out, so the rule only counts **buds in the ear** (0–2).
- Calls come from Quaver's threads as BTA messages to `BTA_ID_SYSTEM` (Bluedroid leaves it to the platform). It is
  registered at each `quaver_bt_av_up()`, because BTA starts afresh with each stack start.
- Any failure (no record, refused channel, refused configuration, the device closing it) is logged and leaves the
  channel closed. A2DP and AVRCP never wait on it.

**The rule** (`apps/quaver_bt_aap.c`, on the UI thread through `SYS_QUAVER_BT`, as the headphones' buttons):
- A count must hold for 0.5 s (debounce) before it counts. The first count after the channel opens is the baseline.
- **Fewer in the ear while playing**, with the device's setting on: pause (`pause_action`), and remember the count
  before it, the time and playback's change counter.
- **Back to that count** (both back, if both came out; one back of two isn't enough): resume (`unpause_action`) only
  if all of these hold, else stay paused, with the reason logged:
  - still paused, and nothing else changed playback since (no play, pause, stop or skip: B-T08's change counter);
  - the setting is still on;
  - within 5 minutes of our pause (from the pause, so a flapping sensor can't stretch it);
  - the sound still goes to Bluetooth (`quaver_bt_routed()`);
  - the sleep timer hasn't run out (its fade, then its stop or power off);
  - Kids Mode's daily time isn't used up.
- **The link goes** (A2DP closed or lost, Bluetooth off, USB, shutdown): the count and any pause of ours are
  forgotten at once, so a reconnect never resumes. Into the case, the disconnect pauses as before (B-T04).

**The setting**: *Pause when an AirPod is removed*, On by default, per device: *Settings → Bluetooth → My devices*,
hold OK on AirPods or Beats. Other devices keep the plain *Forget?* question. It's saved in `devices.txt` as
`noear,` when off, so older files load as On. Turning it off closes the channel at once; on opens it again. As a
per-device setting, the companion app doesn't mirror it.

![On](screenshots/bluetooth/line-light-ear-pause-on.png) ![Off](screenshots/bluetooth/line-light-ear-pause-off.png)

**The Bluetooth log** (`/.quaver/bluetooth/log.txt`) has each step, `aap:` first: the Device ID (vendor, source,
product, and Apple or not), *connecting*, *open*, *handshake, notifications*, each ear packet, each pause and each
resume or why not, and any failure.

**Tested in the simulator with the real stack** (`-DQUAVER_BT_SIM_STACK`). The fake controller's headphones can be
AirPods: they answer the Device ID query (ServiceSearch, then ServiceAttribute, as `SDP_DiDiscover()` asks),
accept PSM `0x1001`, count the handshake and the notification request, send a battery packet and then the ear state,
and send each change. `aap <sound>` in `/.quaver/bt-stack-test.txt` plays the sound to them and writes the results to
`bt-stack-test.out`:

| Step | Result |
| --- | --- |
| AirPods connect | Device ID Apple; AAP open, handshake and notification request received |
| One bud out, back in | paused, resumed |
| One out, then the other; one back; both back | paused; still paused; resumed |
| Paused by the user, bud out and in | stays paused |
| One into the case | paused |
| Played and paused since our pause, bud back | stays paused (*playback changed since*) |
| Setting off; bud out | channel closed; plays on |
| Setting on again | channel opened again |
| Bud out, link drops, reconnects, bud in | paused; stays paused |
| Other headphones (another vendor's Device ID) | no AAP channel tried; audio plays |
| No Device ID record | no AAP channel tried; audio plays |
| AirPods refusing AAP | *channel refused by the device*; audio plays |

All 25 checks passed. The stand-in sim (`build-sim-bt`) takes `esp aap vendor apple|other|none`, `esp aap ear <p>
<s>` and `esp aap close` in `/.quaver/bt-sim-avrcp`. There, the pause, the user playing again first (*not paused
now*, nothing done), and other headphones (*not apple: off*) behave the same.

**On the player:** not yet tried with real AirPods. Turn on the debug file (`.rockbox/bluetooth/debug`), then play,
take a bud out, put it back, take both out, and use the case. The log and `hci.btsnoop` show the Device ID, the
L2CAP set-up and the AAP packets.
