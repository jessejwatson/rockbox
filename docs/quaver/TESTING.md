# Testing the Daily Briefing end to end

The Daily Briefing is built in parts by several tasks (DB-T01 to DB-T10). One automated test checks that they work together. A short
manual check in the simulator then covers what only the player shows.

## The automated test (DB-T11)

`companion/internal/sync/briefing_e2e_test.go` runs in `go test ./...` and so in CI. It needs no network and takes a few seconds.

```sh
(cd companion && go test ./internal/sync -run EndToEnd -v)
```

It uses these fakes:

- **Services:** Open-Meteo (geocoding and forecast), an ICS calendar, a news feed, an Instapaper feed, and a JSON address with a
  `?token=` in it. It also has a feed that answers HTTP 500 and a `command` section (`echo`).
- **Speech:** a speech engine that says each word as a tone of a known length, so the chapters' times can be checked.
- **Music:** the Navidrome fake the other sync tests use.

The briefing is saved to `briefing.yaml` and loaded back, as `quaver briefing` does. It then goes through a real sync into a
temporary card folder.

| Test | What it checks |
|------|----------------|
| `TestBriefingEndToEnd` | **The files:** the episode, its `.chapters`, its `.txt` notes and `cover.jpg` are in `Podcasts/Daily Briefing/`.<br>**state.json:** it records them, with the right size.<br>**Every source is spoken:** the weather place, the calendar event, a headline, the Instapaper item, the JSON value, the command's output and an album new on the card.<br>**The chapters:** one for each part spoken, with the sections' titles, in order, each start within 40 ms of where that part begins in the audio.<br>**The failing feed:** it's left out with a warning and has no chapter.<br>**settings.json:** after the settings merge, the card has the briefing, but no ICS link, Instapaper link, token or command section.<br>**The 18:00 rule:** a sync at 06:30 covers that day. One at 18:30 covers the next day (its forecast and its calendar) and replaces the day before's files. |
| `TestBriefingEndToEndDegrades` | **The writer fails:** with `writer: ai` and no AI writer or no Ollama, the template writer's script is spoken.<br>**The voice isn't installed:** the system voice speaks it.<br>**The voice fails while speaking:** the sync still finishes, and the card keeps the briefing it had.<br>**The briefing is turned off:** nothing is spoken, and the card's briefing stays. |
| `TestBriefingEndToEndOutsideASync` | `sync.MakeBriefing`, which DB-T07's schedule runs, puts the same files on the card and replaces the one before. |
| `TestBriefingEndToEndAI` | DB-T02. Uses a fake Ollama. **The prompt:** it holds the facts and About me. **The AI script:** it is the one spoken. **Ollama stops:** the template's script is spoken the next day. |
| `TestBriefingEndToEndAfter` | DB-T05. **The list:** `/.quaver/briefing-next.m3u8` starts with `#QUAVER-KIND:music`, and lists only files on the card and never the briefing. **The notes:** they say *Up next*. **A briefing prepared ahead of time (DB-T07):** delivered at a sync, it gets its pick then, with *Up next* once in its notes, even when delivered again. **The briefing is turned off:** the list is removed. |
| `TestBriefingEndToEndScheduled` | DB-T07. **Held overnight:** a sync at 21:00 with a 05:30 schedule leaves the card unmounted, not ejected, with *Briefing at 05:30* on the USB screen. **At 05:30:** the card is mounted again, the morning's briefing is made and delivered (that day's calendar), the screen says *Done* and the card is ejected. Not at 05:29. **No card at 05:30:** the briefing is made then and delivered at the 07:00 sync, without being spoken again. |


## In the simulator (by hand)

Build the simulator first ([BUILDING.md](BUILDING.md#4-simulator)). In it:

- Left and right are Prev and Next.
- Enter is Play.
- Insert (or the keypad's `.`) is MENU.
- Backspace is BACK.

1. **Make a card with a briefing.** Its speech is a tone, half a second a word, so each chapter lasts several seconds:

   ```sh
   (cd companion && QUAVER_E2E_CARD=/tmp/briefing-card go test ./internal/sync -run TestBriefingSimCard -v)
   cp -r "/tmp/briefing-card/Podcasts" build-sim/simdisk/
   ```

   `/tmp/briefing-card` must not exist yet.
2. **Find it.** Start `./rockboxui` in `build-sim`, then go to Home → *Podcasts*. *Daily Briefing* is there, with its cover. Open
   it: the episode for *2026-12-17* is listed. The `.txt` and `.chapters` files aren't listed.
3. **Play it.** Now Playing shows *Introduction*, the first chapter.
4. **Skip the chapters.** Press Next: *The weather*, at about 0:06. Each further Next goes to the following chapter, in the order
   in the `.chapters` file: *Your day*, *Headlines*, *Reading list*, *Home*, *Printer*, *New on the card*, *That's all*. Prev
   more than 3 seconds into a chapter goes back to its start.
5. **Open the chapters.** MENU → *Chapters* lists all nine, with their times, on the one playing. OK on *Home* plays from there.
6. **Open the notes.** MENU → *Show Notes* opens the notes: *Daily Briefing*, *2026-12-17 · 1 MIN*, then each section's facts,
   with the news items' links. BACK returns to the menu.
7. **After DB-T10 (Pam's firmware) is merged: what plays next.** Use a card that a real `quaver sync` filled. Its songs must be
   real audio, which the test card's aren't. Set it up with `quaver briefing after music --rules --length "1 album"`, sync it,
   then copy its `Podcasts/Daily Briefing/` and its `.quaver/briefing-next.m3u8` to `simdisk/`. Play the briefing at podcast
   speed 1.5x to its end: the first song in the list plays next, at the
   music's speed (1x), not the podcast's. With `quaver briefing after none`, the list goes at the
   next sync, and nothing plays after the briefing.
   - **Stopping (B-T20)**, with any card that has a briefing and a list (a short briefing and short tracks are quickest):
     hold POWER on Now Playing while the list plays. Playback stays stopped and Home shows, with *Daily Briefing*
     selected; the briefing doesn't start again. OK on Home's card resumes the list's track where it stopped. The same
     for the briefing itself: stopped, it stays stopped; the card resumes it from where it was, and OK on *Daily
     Briefing* plays it. When the list plays out, Home shows *Nothing playing*.
8. **The briefing log (BSA-T04).** Remove `.quaver/briefing-log.txt` and `.quaver/podcasts.state` from `simdisk/`. To have an
   after-briefing playlist, put a `.quaver/briefing-next.m3u8` listing three songs already in `simdisk/Music/`. Play the
   briefing from Home's *Daily Briefing*, then check `simdisk/.quaver/briefing-log.txt`, which starts with
   `# quaver briefing log 1`. The format is DESIGN.md's *Player: the briefing log*.
   - **Next 4 s into *Introduction***: `chapter … 0 <about 4000> 6699 skip`.
   - **Prev twice in *The weather*** (once to restart it, then within 3 s): `chapter … 1 … back`, and nothing for the
     restart. Let *Introduction* play into *The weather*: `chapter … 0 6699 6699 end`.
   - **Next through the chapters**: a `skip` line each, with a few hundred ms heard. Let the last chapters play out: `end`
     lines, and the playlist's first song plays.
   - **Next on the first song**: `track /Music/… <played> <length> skip`. Fast-forward the second to near its end and let
     it play out: `track … end`.
   - **Pause the third, then Music → *Shuffle All***: the session ends, even though the song plays on. Next: `track … left`
     for it (BSA-T17: what started isn't the list's), and the shuffle's next song is the one chosen: a `chose` line when
     it's left (item 9). Shuffle's other songs, even ones that were on the list, write nothing.
   - **Another show's episode with chapters** (a copy of the briefing's `.mp3` and `.chapters` in `/Podcasts/Other Show/`):
     skipping its chapters writes nothing.
   - **Something else started during the briefing**: `chapter … stop` for the chapter playing. **Switching off** (closing
     the simulator's window, or `pkill -TERM rockboxui`, which shuts it down cleanly) during the briefing does the same.
   - **The cap**: fill the file to just under 64 KiB (old lines), then play. It drops to about 32 KiB, starting with the
     header and then a whole line, and keeps the newest lines.

9. **Leaving the pick, and the music chosen after the briefing (BSA-T17).** As item 8, with a 6 s briefing (any audio file
   in `simdisk/Podcasts/Daily Briefing/`) and a list whose first track is short (an 8 s `.wav` in `simdisk/Music/`)
   then two songs. The chosen track is remembered until the simulator restarts, so restart it between the steps. Hold
   POWER on Now Playing to stop.
   - **The list, then an album:** let the briefing and the short track play out, then within 2 minutes choose an album
     (Music → Artists → an artist → an album → its first song) while a list song plays. You get `track … left` for the
     list song and, when you stop the album's song, one `chose /Music/… <played> <length> stop`. Choosing another song
     of the album then writes nothing.
   - **The reasons as before:** the short track `track … end`, Next on the first song `track … skip`, stop on the next
     `track … stop` (the briefing starting again after that stop isn't `left`).
   - **Not music, or too late:** without a list, let the briefing play out, then play a podcast episode and a sound, and
     stop each: no line. Wait until 2 minutes after the briefing's end, then Music → *Shuffle All* and stop: no line.

## Bluetooth: pause and play from the headphones, on any screen (B-T17)

Taking an AirPod out, putting it back, and the headphones' Pause and Play must pause and resume on any screen. Only
the screen that's showing is drawn: never the player over another one.

1. **Build** the simulator with the Bluetooth stack (`build-sim-bt`: `--define=QUAVER_BLUETOOTH
   --define=QUAVER_BT_SIM_STACK`). Run it with `SDL_AUDIODRIVER=dummy` if the machine has no sound device.
2. **Play something long.** A playlist with one 20-minute WAV works: Home → *Music* → *Playlists*.
3. **Connect fake AirPods.** Write a line to `/.quaver/bt-stack-test.txt` on the sim's disk. The results are added to
   `/.quaver/bt-stack-test.out`, one `== ` line per command:

   ```sh
   echo connect > build-sim-bt/simdisk/.quaver/bt-stack-test.txt
   ```

4. **On each screen,** send these four, a few seconds apart, and look at the screen after each one:
   `ear 1 0` (a bud out: pauses), `ear 0 0` (back in: resumes), `key pause`, `key play`.

   | Screen | How to get there | Expected |
   |---|---|---|
   | Now Playing | Play the playlist | The play/pause icon changes (Orbit theme), the time stops and goes on |
   | Pomodoro over the player | Start a Pomodoro from Home, go to Now Playing, hold BACK | Only the timer; it keeps counting |
   | Pomodoro from Home | Home → *Pomodoro* | Only the timer; it keeps counting |
   | Sounds | Home → *Sounds* | Only the list |
   | A menu | Home → *Settings* | Only the menu |

5. **Disconnect:** `disconnect`. B-T16's `aap` test (`aap /Music/<file>`) must still pass.


## Bluetooth: shutdown with headphones connected (B-T21)

Shutting down must take about as long with Bluetooth on as with it off: around a second in the simulator. Before
B-T21 a connected link held *Shutting down* for ~7 s in the simulator and ~10 s on the player.

1. **Build and connect** as in B-T17 above (steps 1 to 3), with *Settings → Bluetooth* on, and play something.
2. **Shut down** the simulator from its host: `pkill -TERM rockboxui` (the window's close does the same). Time it
   from the signal to the process's end:

   ```sh
   t0=$(date +%s%N); pkill -TERM rockboxui; while pgrep rockboxui >/dev/null; do sleep 0.05; done
   echo $(( ($(date +%s%N) - t0) / 1000000 )) ms
   ```

3. **Expected:** about 1 s, as with Bluetooth off, and `/.quaver/bluetooth/log.txt` ends with
   `quaver: off: 1 link dropped: gone after N ms` (N well under 1000). *still up* there means the link didn't close
   in the second allowed, and the stack's disable waited for it: the old delay.
4. **Saved anyway:** start it again: Music's resume card shows the track and position that were playing.
5. **On the player:** the same with real headphones connected: *Shutting down* for a second or two, not ten.

## USB: the computer gets the card at every plug (B-T22)

Every plug must reach *All threads have acknowledged the connect*, with Bluetooth off, on and idle, on with headphones
connected, and with a mix playing. Before B-T22, Bluetooth on or a mix meant it never did. On the player that meant the
Mac never saw the card until a reboot.

1. **Build** the simulator with `-DQUAVER_BLUETOOTH -DQUAVER_BT_SIM_STACK` (as for B-T10 in BLUETOOTH.md). For the mix,
   put a 44.1 kHz WAV in `simdisk/Sounds/`.
2. **Write the test** to `simdisk/.quaver/usb-test.txt`, one condition a line:

   | Line | What it does |
   |---|---|
   | `cycles <n>` | plug and unplug n times (20) |
   | `plugged <s>` | seconds plugged in (4) |
   | `unplugged <s>` | seconds unplugged (3) |
   | `bt` | Bluetooth on through its setting; without it, Bluetooth is turned off first |
   | `headset` | also connects the fake headphones before each plug |
   | `mix <a>|<b>` | a mix of those `/Sounds` files plays first |

3. **Run it** headless, with stdout timestamped, since the sim's own ack lines are the measurement:

   ```sh
   SDL_AUDIODRIVER=dummy xvfb-run ./rockboxui --nobackground 2>&1 \
     | python3 -u -c 'import sys,time; t=time.monotonic()
   for l in sys.stdin: print("%.3f" % (time.monotonic()-t), l, end="")' > usb.log
   ```

   It starts 5 s after boot. `simdisk/.quaver/usb-test.out` gets a line per plug, with the time to the UI's ack, and
   ends with `== 20 of 20 acknowledged`. Stop the sim then.
4. **Read the log.** For each `quaver usb test: plug <n>`, a `Waiting for <k> acks` line follows, then
   `All threads have acknowledged the connect` before `quaver usb test: unplug <n>`. The time between the plug and
   that line is the connect.
5. **Expected** (DESIGN.md, *The connect*): every plug acknowledged, with Bluetooth off or a mix in about 25-40 ms
   (stable takes 22 ms), and with Bluetooth on, idle or connected, in about 300 ms (Bluetooth's off).
6. **On the player:** with Bluetooth on and headphones connected, after playing a mix, plug into the Mac 20 times. It
   appears each time within a second or two, with no reboot.

## Bluetooth: turning it off while the controller still talks (B-T23)

Turning Bluetooth off with AirPods connected must never panic, however much the controller sends during the off.
Before B-T23 a packet that arrived while the stack was being torn down ended in *bt assert list.c:53*.

1. **Build** `build-sim-bt` with the stack, as in B-T17 above, and start it with *Settings → Bluetooth* off.
2. **Run the toggles** with the fake controller sending an event every tick through each off:

   ```sh
   echo "toggle 100 chatter" > build-sim-bt/simdisk/.quaver/bt-stack-test.txt
   ```

   Each cycle turns Bluetooth on as the setting does, connects fake AirPods (AAP on) every other time, turns it off,
   and leaves it off 15 s. Scroll a list meanwhile (Home, up and down).
3. **Expected:** a `toggle N connected|idle: … ok` line per cycle in `/.quaver/bt-stack-test.out`, `== toggle 100
   chatter: 0 of 100 failed`, and no panic. `pool LEFT` on a line means a thread didn't end (see `log.txt`).
4. **On the player:** turn Bluetooth off with AirPods connected and in the ears, then scroll right away: no panic,
   and *Settings → Bluetooth* back to *Off* within a second or two.
