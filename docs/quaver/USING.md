# Using Quaver

See [INSTALL.md](INSTALL.md) to put Quaver on a card. This page covers the player first, then the
companion app.

## On the player

### Menus

Home has four items: **Player**, **Music**, **Podcasts** and **Settings**. In the Line theme, *Player* is a card
with the song now playing: its cover, title, artist and album, and how far it has got. With nothing playing it says
*Nothing playing — Pick something in Music or Podcasts*. The selected item has a border in your accent colour. Home
has no *Jump to top* or *Jump to bottom* buttons.

On Line's Home the card, *Music* and *Podcasts* fill the screen, and *Settings* is under them. Turning the wheel
moves the selection over the card, *Music* and *Podcasts*. At *Podcasts* it stops, as at the end of a list; keep
turning (three slow clicks after a pause, as for *Jump to top*) and *Music* and *Podcasts* slide up under the card,
uncovering *Settings*, which is then selected: it has no border, its name turns to your accent colour instead.
As they slide, the card shrinks to half its height, keeping the cover and the title (and the artist), so up to three
of the rows under it fit at once. One click back slides them down again, to *Podcasts*, and the card grows back. A
fast spin stops at *Podcasts*. Orbit's Home has the same four items on its ring.

| Home | The hidden part shown |
|---|---|
| ![Line's Home with the card whole](screenshots/home/whole-light.png) | ![Line's Home with the card small and three rows under it](screenshots/home/compact-light.png) |

**Daily Briefing** is a fifth item, between *Podcasts* and *Settings*, when the companion has put a briefing on the
card (see [Daily Briefing](#daily-briefing)). On Line's Home it's in the hidden part with *Settings*: the same slide
moves *Music* and *Podcasts* up under the card and brings up *Daily Briefing* first, selected, with the rows after
it under it. Turning on moves down them, sliding them up when you pass the last one shown. From *Daily Briefing*, one click back slides down to
*Podcasts*. On Orbit's ring it's between *Podcasts* and *Settings*. OK on it goes straight to Now Playing with the
latest briefing, from where you left it, or from the start if you haven't started it or finished it; there's no list.
BACK in Now Playing returns to Home on *Daily Briefing*. Without a briefing on the card the item isn't there, and Home
is as above. The player checks after each sync.

**Player** opens Now Playing. When you turn the player on, it starts on Home, silent. Home's card then shows what
**Player** would carry on with: the cover, the title, the artist and the album, and how far you got. That's the song,
the episode or the Daily Briefing you last played, or the sound if you last played a sound (OK then opens Sounds).
The card is the same when playback stops while you're on Home, for example at the end of a sleep timer. OK on it
carries on from there. With nothing to carry on with (a new card, a playlist that finished or was cleared, or the
file was removed), it says "Nothing playing", and **Player** opens Music instead. If the song was removed, the card
shows the one after it, which is what plays. In Kids Mode it only shows what Kids Mode allows.

To start playing as soon as the player turns on, as before, turn on *Settings → Behaviour → Resume on Power On*. It
is off by default. A player that was set up before this change turns it off too, unless you had changed it yourself.
It then starts in Now Playing, and stays there.

| Line | Orbit |
|---|---|
| ![Line's Home showing the song to carry on with](screenshots/home-last/line-light-song.png) | ![Orbit's Home showing the episode to carry on with](screenshots/home-last/orbit-dark-episode.png) |

Just after a sync, at power on or when you unplug, the player may be adding the new songs to its database. That
takes all its memory for a while (a minute or more on a large card), so **Player** waits: after a second it shows
*Committing database* with a progress bar, and Now Playing opens as soon as the update is done. Press BACK to go
back to Home meanwhile: the song then resumes by itself when the database update finishes.

**Podcasts** lists your shows: see [Podcasts](#podcasts).

**Music** is the database, plus your playlists and favourites. At the top, under the big *Music* title, a
**resume card** shows the last song Music played: its cover, its title and where it was playing from (*Album ·
Artist*, *Playlist: Road Trip*, *Shuffle All*), with a thin line for how far into the song it got. Music opens
with the card selected, so one OK carries on: the same song in the same list (album, artist, playlist…), from where
it stopped, in Now Playing. Turn the wheel to move down to the views below it. A card that isn't selected has a
plain border; the selected one has a border in your accent colour. With nothing to resume (a new card, or the song's
file is gone) there's no card and Music starts at *Shuffle All*. Orbit shows the same card beside the ring when it is
selected; on the ring it is the first item, named after the song.

| View | Shows |
|------|-------|
| Shuffle All | Every song, shuffled |
| Recently Added | Albums, newest first (by the date the companion gives each file, which matches the server) |
| Artists | Album artists, then their albums oldest first as "Album (Year)", then tracks |
| Albums | Every album as "Artist - Album", in artist order |
| Songs | Every song as "Title - Artist" |
| Most Played / Recently Played | The top 100, from the player's own play counts |
| Genres | Genre, then album artist, then album |
| Playlists | The playlists the companion syncs to `/Playlists` |
| Favourites | Your starred songs (`/Playlists/Favourites.m3u8`): pick one to play the list from there |

The database is Rockbox's own. It only scans `/Music` and `/Playlists`, and it adds new songs at
boot and after USB (Database auto-update is on). A new card has no database yet: opening *Music*
asks *Database is not ready / Initialize Now* (or use *Settings → Advanced → General Settings →
Database → Initialize Now*). After Yes, *Music* shows *Building database… N found*, then
*Committing database [x/y]*, and opens when it's done. BACK leaves it building; opening *Music*
again shows the progress, not the question. Don't switch the player off while it builds or commits:
that leaves the database broken until *Initialize Now*. Until it's ready, your playlists and
favourites are in *Settings → Advanced → Files → Playlists*.

After each boot and USB unplug the update commits the database, which takes a few minutes for a
large library. Songs can't be listed meanwhile, so opening *Music*, or a row inside it, waits
and opens when it's done. A wait under a second shows nothing; a longer one shows *Committing
database* with a progress bar, for at least a second and a half. BACK leaves the wait (from Home,
back to Home); the update carries on.

### Settings

**Settings** has only what you need day to day; everything else is in **Advanced**:

| Menu | Has |
|------|-----|
| **Appearance** | *Light / Dark* (with *Light from* and *Dark from* when it's Scheduled), *Colours*, *Theme* (see below) |
| **Behaviour** | *Resume on Power On*, *Sleep Timer*, then four groups and *Date & Time*. **Pomodoro**: *End* (*Chime and fade music*, the default, *Chime only* or *Fade music only*), *Maximum* (how far the Pomodoro's dial goes: 30 min to 6 h, 2 h at first; from your computer `quaver settings set pomodoro-max 1h`), *Keep screen on* (No at first. Yes: while a timer runs and the Pomodoro screen is open, the screen doesn't time out. Paused, stopped, ended or on another screen, *Screen → Timeout* applies again. POWER still turns the screen off; `quaver settings set pomodoro-screen-on yes`). **Screen**: *Brightness*, *Timeout*. **Power & battery**: *Auto Power Off*, *Power Button* and *Power Button Double-Press* (see [Controls](#controls)), *Battery Care* (see [Battery care](#battery-care)). **Lists & scrolling**: *Scrolling*, *List Wraparound*, *Jump Letter* |
| **Sound** | *Volume Limit*, *EQ Preset*, *Balance*, *ReplayGain* (Track, Album, Track Gain if Shuffling (the default) or Off), *Crossfade* |
| **Bluetooth** | On or off (off at first), your devices and the ones nearby (see [Bluetooth](#bluetooth)). In betas only, for now |
| **About** | Quaver and Rockbox versions, the model, storage used and free, battery |
| **Advanced** | The complete Rockbox Settings menu, unchanged (Sound, Playback, General and Theme Settings, Time & Date, Main Menu, Manage Settings), then the *Files* browser, *Plugins*, *Recent Bookmarks*, **Shortcuts** and *System* |

Each item is the ordinary Rockbox setting under a plainer name, so changing it in *Behaviour* or *Sound* is the same
as changing it in *Advanced*, and it's kept when you turn the player off.

**EQ Preset:** *Flat* turns the equalizer off; *Bass*, *Treble* and *Vocal* set its bands (bass up to +6 dB, treble
up to +6 dB, or the voice range up 3 dB with the lows down) and turn it on; *Custom* turns it on as you last left it
and opens the full equalizer. Picking a preset replaces the band gains, so save your own first (*Custom → Save EQ
Preset*) if you've tuned them.

**Shortcuts** (in *Advanced*) starts with *Favourites*, *Playlists folder* and *Music folder*. Hold OK on an item to
add your own.

### Bluetooth

**New, and being tested.** Betas have Bluetooth for headphones and speakers. It's off until you turn it on, and
costs no battery while off. Stable releases get it once it's proven on the player. It needs hardware revision 4
(*System → Debug (Keep Out) → Device data*).

- **Turn it on:** *Settings → Bluetooth*, press it so it says *Bluetooth: On*. The player looks for devices nearby.
- **Pair:** put the headphones in pairing mode (AirPods: in the case, lid open, hold the button on the back until
  the light flashes white), then select them under *Other devices*. Headphones without a screen pair straight away;
  a speaker or a phone that shows a number asks *Does … show 482 913?*, so check it's the same and answer Yes.
- **Then:** everything plays to the headphones. Their buttons play, pause and skip, and the volume buttons change their
  volume. A message says when they connect or disconnect.
- **Your devices** are under *My devices*. Select one to connect or disconnect it, hold OK to forget it.
- **AirPods and Beats:** take a bud out while something plays and it pauses; put it back and it plays on (within
  five minutes, if you haven't played or paused anything yourself since). To turn this off, hold OK on them under
  *My devices* and set *Pause when an AirPod is removed* to Off.
- **Reconnecting by itself:**
  - Turning Bluetooth (or the player) on connects to the last headphones: up to three tries, within about half a minute.
  - Take the headphones out of their case and they connect to the player by themselves.
  - Walk out of range and the music pauses. Back within about half a minute, it reconnects; later, select them in
    *My devices*, or put them in the case and take them out again.
  - Put them in their case or switch them off, and the music pauses and they stay disconnected.
  - You never need to forget and pair again to fix a connection. If the headphones lost their pairing (reset), the
    next *Connect* pairs them again.
- **The player never shows up as discoverable**: nothing can pair with it unless you start the pairing on the player.

**If something goes wrong:** create an empty file `.rockbox/bluetooth/debug` on the card, turn Bluetooth off and on,
and try again. The player then records what Bluetooth does in `.rockbox/bluetooth/` (`devices-log.txt` and
`hci.btsnoop`, with pairing keys blanked out). Send those, with `.quaver/bluetooth/log.txt` and the time it went wrong.
Never send the `bt_config` files in `.quaver/bluetooth/`: they hold your devices' pairing keys. The companion never
copies or syncs them.

### Battery care

*Settings → Behaviour → Power & battery → Battery Care → Charge Limit* stops charging at **60%**, **70%**, **80%** or **90%** while the
player stays plugged in, which is easier on the battery than sitting at 100% every night. It's **Off** by default.

- It's new and hasn't been measured on a real player yet. Try it with the [device checklist](#device-checklist) first.
- The battery moves around the limit: charging starts again 5% under it, and can go a few percent over.
- A player plugged in above the limit stays where it is. It isn't discharged.
- Under 30% it always charges.
- With a scheduled briefing, it charges to full from about 90 minutes before.
- The USB screen says *Battery care: holding at 80%* while it holds.
- **Status** shows what it's doing: the charger on or off, the charge current, the battery's voltage and percentage.
- Turning it off, unplugging, or restarting the player turns charging back on. If the player ever doesn't charge while
  it's off, turn it on once.

From your computer: `quaver settings set battery-care 80` (`off`, `60`, `70`, `80`, `90`).

### Kids Mode on the player

Choose what's allowed and the limits on the computer first (see [Kids Mode](#kids-mode)), and sync. The PIN can be set
there or on the player.

- **Turn it on:** on Home, turn the wheel past the last item to the hidden rows, and pick *Kids Mode*, then *Turn On*.
  It asks first, and shows how much is allowed. If there's no PIN yet, you set one. It stays on after a restart.
- **Leave it:** pick *Leave Kids Mode* in the same place, enter the PIN, and pick *Leave Kids Mode* again. Turn the wheel to a digit on the dial and
  press OK, four times. BACK takes a digit back, or cancels. After five wrong PINs you wait a minute.
- **Change the PIN:** *Kids Mode*, then *Change PIN* (or *Set PIN*): the current PIN, then the new one twice. In Kids
  Mode, it's offered after you enter the PIN. The player uses the new PIN at once, and the next sync brings it to your
  computers. If you changed the PIN on a computer since the player's last sync, the computer's wins. Forgotten it? Set
  a new one on the computer.
- **What plays:** only what's allowed. Anything else stops or doesn't start, including what an adult was playing.
- **Volume:** no louder than the limit. Your own Volume Limit comes back when you leave Kids Mode, and so
  do the volumes of Music, Podcasts, the Daily Briefing and Sounds, except one changed with the buttons meanwhile.
- **The day's limit:** playback pauses with *That's all for today*. OK and the PIN give 15, 30 or 60 minutes more.
- **Bedtime:** *It's bedtime*. OK and the PIN allow playing until the morning.
- **No changes:** hold OK does nothing in the lists, and the Now Playing menu can't like songs or edit playlists.

The limits use the player's clock: set it in *Settings → Behaviour → Date & Time*. Until it's set there's no bedtime.

### Appearance

*Settings → Appearance*:

- **Light / Dark:** **Dark** (the default), **Light** or **Scheduled**. With Scheduled, two more items appear: the
  player uses the light version from *Light from* (default 07:00) and the dark version from *Dark from* (default
  19:00), using its clock. Set the clock in *Settings → Behaviour → Date & Time*. The switch happens within half a
  minute of the boundary, while you use the player. (In `config.cfg` Scheduled is still `appearance: auto`.)
- **Colours:** the accent colour, **Original** (the default), **Red**, **Amber**, **Green**, **Violet** or **Pink**.
- **Theme:** the style, **Line** (the default) or **Orbit**.

A new card starts in **Line Dark**. Changing Light / Dark, Colours or Theme applies the new look at once.

Each combination is an ordinary Rockbox theme (`/.rockbox/themes/quaver-<style>-<mode>.cfg`, for example
`quaver-orbit-dark.cfg`, or `quaver-orbit-dark-amber.cfg` with a colour other than Original), so *Advanced → Theme
Settings* works as usual. Changing Light / Dark, Colours or Theme loads a Quaver theme again.

### Controls

The same in every theme, from the designs:

| Control | In lists and menus | On Now Playing |
|---------|--------------------|----------------|
| Wheel | Moves through the list, in the direction set by *Scrolling* (below). Spin fast in a long list and the first letter of the item you're on shows large in the middle of the screen, so you can see where you are in A–Z. It goes about half a second after you stop. | **Sets the volume** |
| OK | Opens the item | Play / pause |
| Hold OK | **Context menu** for the item (*Playing Next…*, *Add to Playlist…*, *Show Track Info*, …). Hold OK on an item for its options (a faint ⋮ at the right of the selected item marks them, in Line) | The **Now Playing menu** |
| MENU | The **[Now Playing menu](#now-playing-menu)** | The Now Playing menu |
| Hold MENU | **Home** | Home |
| BACK | Up one level, to the item you opened | Back to the screen you opened it from (see [BACK](#back)) |
| Hold BACK | **Jumps to Now Playing** (resumes the last song if nothing is playing; with nothing to resume, opens Music) | |
| Prev / Next | | Previous / next song; hold to seek. In a podcast episode with chapters: previous / next chapter (see [Podcasts](#podcasts)) |
| Volume keys | Volume | Volume |
| POWER | See [Power button](#power-button) | |
| Hold POWER | Turns the player off | Stops the song, then turns the player off |

The jump letter only shows in lists of 30 items or more, on the theme's highlight colour. Turn it off in *Settings → Behaviour → Lists & scrolling → Jump Letter*.

**Scrolling** (*Settings → Behaviour → Lists & scrolling → Scrolling*) sets which way lists and menus move when you turn the wheel:
- **Natural:** the list moves with your finger, as if you were turning the list itself (in Orbit, the arc turns with
  the wheel). Turning clockwise moves the list down, so the highlight goes to the item above.
- **Standard:** the highlight moves with your finger. Turning clockwise moves the highlight down, to the next item.

Standard is the default in both themes; pick Natural if you prefer it. It stays as you set it when you change the
theme. It applies to every list and menu,
including a setting's value list, except Line's Home: there the highlight moves over a page that stays put, so
clockwise always moves it down (Player → Music → Podcasts, then on to Settings). Orbit's Home is a turning ring, so it follows the setting. The wheel's volume on Now Playing, Prev / Next and seeking don't
change. Clockwise is the direction that turns the volume up on Now Playing.

**List Wraparound** (*Settings → Behaviour → Lists & scrolling → List Wraparound*): **Off** (the default), the wheel stops at the first
and last item of a list. **On**, turning past the last item goes to the first, and past the first to the last. It
applies to every list and menu, in both themes.

The playlist (upstream's *View Playlist*) is *Playing Next* in the Now Playing menu.

#### Now Playing menu

MENU opens it from any list, menu or Now Playing, and so does hold OK on Now Playing. It's a list in your theme's own
style:

| Item | OK |
|------|----|
| **Shuffle: Off / On** | Switches shuffle |
| **Repeat: Off / All / One** | The next value. *Repeat Shuffle* and *A-B* (set in *Advanced*) go to Off |
| **Speed: 1x** | Opens the speed picker (below): 0.5x to 2.5x in steps of 0.25x. Music, podcasts and the Daily Briefing each have their own speed; the row shows the one for what's playing (with nothing playing, what played last). The pitch stays the same, so voices sound natural |
| **Like** / **Liked** | Adds the song to your favourites (*Liked*), or takes it out (*Removed from Favourites*). The next sync stars or unstars it on the server |
| **Add to Playlist** | A list of your playlists in `/Playlists` (not Favourites) and **New Playlist…**, which asks for a name. Adds the song at the end unless it's there already (*Added to …*, *Already in …*) |
| **Sleep Timer: Off / 30s … 12h** | Opens the sleep timer picker (below) |
| **Playing Next** | The queue. BACK returns to the menu; OK on a song plays it and closes the menu, back to Now Playing; hold BACK goes to Now Playing too |
| **Show Notes** | Only while a podcast episode with notes plays: its notes in the [text viewer](#podcasts). BACK returns to the menu |
| **Chapters** | Only while a podcast episode with chapters plays: its chapters (*12:34 Topic*), on the one playing (marked *Playing*). OK plays from that chapter and goes to Now Playing; BACK returns to the menu |

- The values change in place and the menu stays open, so you can press OK again for the next value.
- BACK or MENU closes it, back on the screen and item you were on. Hold MENU goes Home, hold BACK goes to Now Playing.
  In *Playing Next* and the playlist list opened from it, MENU does nothing.
- In a setting's value list (*Screen → Timeout*'s choices, for example), MENU and hold MENU first close the list without
  changing the setting, then open the menu or go Home. Hold OK there moves to the setting's default value; OK keeps it
  and BACK leaves the setting as it was.
- **Line** and **Orbit** show the state on Now Playing without opening the menu: a heart at the bottom left (filled in the accent
  colour when the song is liked, grey when it isn't), and Shuffle and Repeat at the bottom right (grey when off, the
  accent colour when on). Repeat's icon shows the mode: two arrows for *All*, one loop with a 1 for *One*, the shuffle
  arrows for *Repeat Shuffle* and two bars for *A-B*. They only show the state; MENU opens the menu to change it.
  While the sleep timer runs, the time left shows in grey next to the heart: *1h 15min*, *5min*, then the seconds
  (*45s*) in the last minute. A speed other than 1x shows in the accent colour, such as *1.5x*: in Line just left of
  Shuffle, in Orbit above Shuffle and Repeat. At 1x nothing shows.
- With nothing playing, it has only Shuffle, Repeat, Speed and Sleep Timer.

**Line's Now Playing** shows the elapsed time in big digits with the length after it, and under it the progress as
20 segments in your accent colour. While you change the volume, the time and segments show the volume in dB
instead, the segments filled up to it, and come back two seconds after you stop. The next song is at the bottom, between the
heart and the shuffle and repeat icons.

**Line's lists** keep the item you're on in the middle of the screen, in larger type and your accent colour, and
the list moves past it. At the top of a list its name is above the first item, large, with its icon; scroll down and
it moves away with the list, and the name shows small in the header instead. In an album, each song's track number
is in small grey type before its title. Below the last item is **Jump to top**: keep turning past the last item to select
it, and OK takes you back to the first. Keep turning up past the first item and **Jump to bottom** appears above it;
OK takes you to the last. The buttons are in lists of three items or more, with *List Wraparound* off. Home, Settings and every other list look the same.
- Shuffle, Repeat and Speed are kept when you turn the player off. Sleep Timer shows Off again after a restart.
- Speed is three settings: one for podcast episodes (anything in `/Podcasts`), one for the Daily Briefing, and one for
  everything else, so podcasts can play at 1.5x, the briefing at 1.25x and songs at 1x. Each track plays at its own
  kind's speed from its first second: start a song while an episode plays, or the reverse, and the speed changes with
  it. A change takes effect at once, mid-song, with no gap. A speed you set before this version is the music speed;
  podcasts start at 1x, and so does the briefing (until this version it played at the podcast speed). It uses Rockbox's *Timestretch* (*Settings → Advanced → Sound Settings*), which Quaver turns on by default. If you
  turn Timestretch off, Speed shows 1x; choosing Speed turns it back on and opens the picker if nothing is playing,
  otherwise it asks for a restart (*Please reboot to enable*). A bookmark or the pitch screen can set a speed between
  the steps (*1.37x*); the picker opens at the nearest step.
- **Volume** is four settings: Music, Podcasts, the Daily Briefing and Sounds each remember their own, also when the
  player is off. Whatever way you change it, the volume you set is for what's playing, or what played last when nothing
  is. Start something from another section and it plays at that section's volume. The first time you use this version,
  all four start at the volume you had. The last minute's fade of a sound isn't remembered. *Volume Limit* and Kids
  Mode's limit hold every section down while they're on; raise the limit, or leave Kids Mode, and a section that was
  louder goes back to its own volume. While the player is a computer's USB sound card, the computer's volume is used
  and isn't kept.
- *Settings → Behaviour → Sleep Timer* opens the same picker for the same timer.
- The player writes playlists the way the companion does (`#EXTINF` and a path relative to `/Playlists`, such as
  `../Music/Artist/Album/01 Song.flac`). The next sync sends your changes to the server: songs you add to a synced
  playlist are added in Navidrome, songs you take out are removed, and a playlist you make on the player (*New
  Playlist…*) is created in Navidrome and synced from then on. See [Playlists on the player](#playlists-on-the-player).

**The sleep timer picker** fills the screen in your theme's colours with the time large in the middle. In Orbit, a
ring of ticks round it fills clockwise as the time gets longer, like the volume display. In Line, a bar of segments
under it fills from the left.

- Turn the wheel (or press PREV / NEXT) to change the time: Off, 30s, 1min, 2, 3, 4, 5min, then every 5 minutes to
  1h, then every 15 minutes to 12h. Clockwise is longer. It stops at Off and at 12h, and doesn't wrap round.
- It opens at the timer as it is: Off if no timer is running, otherwise the time left, rounded up to the next step
  (a 1h timer with 22 minutes gone opens at 40min).
- **OK** sets the time and closes. The timer starts again from now with that time; Off stops it.
- **BACK** (or MENU) closes without changing anything. Hold MENU goes Home.
- **Hold OK** turns the timer off and closes. (OK is the Play button on the H2, so holding Play does the same.)
- The volume buttons still change the volume while it's open.
- When the timer runs out, the player turns off (or pauses if it's charging or on USB). The row then shows Off.

**The speed picker** looks and works like the sleep timer picker: full screen in your theme's colours, the speed
large in the middle (*1.25x*) with *MUSIC SPEED*, *PODCAST SPEED* or *BRIEFING SPEED* under it: the speed of what's
playing, or of what played last when nothing is (music on a new card). In Orbit the ring of ticks fills clockwise as the speed rises,
full at 2.5x; in Line the bar of segments fills from the left.

- Turn the wheel (or press PREV / NEXT) to change it: 0.5x, 0.75x, 1x, 1.25x … 2.5x. Clockwise is faster. It stops at
  0.5x and at 2.5x, and doesn't wrap round.
- It opens at that kind's speed now.
- **OK** sets the speed and closes; what's playing changes speed at once, at the same pitch. The other kind keeps
  its own speed.
- **BACK** (or MENU) closes without changing anything. Hold MENU goes Home.
- **Hold OK** sets that kind to 1x and closes.
- The volume buttons still change the volume while it's open.

#### Power button

*Settings → Behaviour → Power & battery → Power Button* sets what a short press of POWER does:

| Power Button | Short press | Then |
|--------------|-------------|------|
| **Screen Off and Lock** (default) | Turns the screen off and locks the buttons, like a phone | The volume keys still change the volume, and the screen stays off. Every other button does nothing. Press POWER again to unlock and turn the screen on |
| **Turn Off Screen** | Turns the screen off | Any button turns it on again (see [When the screen is off](#when-the-screen-is-off) for what that press does). POWER only turns it on |
| **Lock Buttons** | Locks the buttons and shows *Buttons Locked*; the screen stays as it is | Other buttons show *Buttons Locked*. Press POWER again to unlock (*Buttons Unlocked*) |

- Holding POWER turns the player off with any setting, locked or not.
- When the screen has gone off by itself (*Screen → Timeout*), a short press of POWER only turns it on.
- Plugging in USB unlocks the player and turns the screen on for the USB screen. So does turning off for the sleep
  timer, *Auto Power Off* or a low battery, so you see the shutdown message.
- The setting is kept when you turn the player off. You can also set it from your computer: `quaver settings set
  power-button lock`. The values are `lock`, `screen off` and `screen off and lock`.

#### Power button double-press

Press POWER twice quickly (the second press within about a third of a second) to do what *Settings → Behaviour →
Power & battery → Power Button Double-Press* says:

| Power Button Double-Press | Two quick presses of POWER |
|---------------------------|----------------------------|
| **Bluetooth Settings** (default) | Opens *Settings → Bluetooth* |
| **Turn Bluetooth On/Off** | Turns Bluetooth on or off, and says which (*Bluetooth: On*) |
| **Play/Pause** | Plays or pauses; with nothing playing, plays what played last |
| **Sleep Timer** | Opens the Sleep Timer |
| **Pomodoro** | Opens the Pomodoro |
| **Sounds** | Opens *Sounds* |
| **Home** | Goes Home, as holding MENU does |
| **Nothing** | Nothing: each press is a single press |

- A screen opens over the one you're on, from a list (a menu, *Music*, Home, Settings) or Now Playing. BACK closes it
  and you're where you were; hold MENU there goes Home. In a picker, a question, a text box or a plugin nothing
  opens.
- While it isn't *Nothing*, a single press of POWER waits that third of a second before it does what *Power Button*
  says, to see whether a second press follows. With *Nothing* it's at once, as before.
- With the screen off (by itself, or by POWER), the first press turns the screen on (and unlocks it) at once; a quick
  second press then does the double-press too.
- Holding POWER still turns the player off (and on Now Playing stops first), whatever this says.
- In Kids Mode only *Play/Pause* works; with any other setting the presses are single presses.
- Players built without Bluetooth have neither Bluetooth choice, and *Nothing* is their default.
- From your computer: `quaver settings set power-double-press home`. The values are `bluetooth settings`,
  `bluetooth on off`, `play pause`, `sleep timer`, `pomodoro`, `sounds`, `home` and `nothing`.

#### When the screen is off

When the screen has gone off (by itself after *Screen → Timeout*, or with POWER on *Turn Off Screen*):
- **In a list or menu** (Music, Podcasts, Playlists, Settings, the Now Playing menu…), the first press only turns the screen
  on, so you see where you are before anything happens. That includes holding a button (holding MENU doesn't go
  Home) and the first click of the wheel.
- **On Now Playing**, a press does its job straight away: OK pauses or plays, MENU opens the Now Playing menu, and
  the wheel changes the volume.
- **The volume buttons** change the volume on every screen, without the extra press.
- With *Screen Off and Lock*, every button except the volume buttons and POWER does nothing, as above.

### BACK

One short press of BACK always takes you back to the screen you came from, on the item you left. Hold BACK goes to
Now Playing.

| Screen | BACK | Hold BACK |
|--------|------|-----------|
| Home | Nothing: it's the top | Now Playing |
| Now Playing | The screen you opened it from: Home after turning the player on or after *Player*, the list you played the song from, or *Settings* after hold BACK there | Nothing |
| *Music* lists, *Playlists*, *Favourites*, *Podcasts* | Up one level; from *Music* or *Podcasts*, Home | Now Playing |
| *Settings* and its menus | Up one level; from *Settings*, Home | Now Playing |
| A setting's value list | Closes it without changing the setting (so do MENU, then the Now Playing menu, and hold MENU, then Home) | Closes it without changing the setting, then Now Playing |
| *About*, *System → Rockbox Info* and similar info screens | Up one level | Now Playing |
| *Advanced → Files*, *Plugins*, *Recent Bookmarks*, *Shortcuts*, *System* | Up one level; from the top, *Advanced* | Now Playing |
| A plugin opened from *Plugins* | Leaves it (most plugins), back to the plugin list | Depends on the plugin |
| *PictureFlow* | Up one level (track list to albums), then the list you opened it from | Depends on the plugin |
| *Set Time/Date* | Leaves without changing the time | Leaves without changing the time, then Now Playing |
| Now Playing menu (MENU) | Closes it, back where you were | Now Playing |
| Context menu (hold OK in a list) | Closes it | Now Playing |
| *Pitch*, or a plugin opened from the context menu | Now Playing (the context menu closes when you pick an item) | Now Playing |
| USB (connected) | Nothing; unplug to leave. You return to Home | Nothing |
| Keyboard (naming a playlist, for example) | Deletes a character; with nothing typed, cancels. POWER cancels too | Deletes characters while held (it doesn't cancel) |

Now Playing opened from *Settings* returns to the top of *Settings*, not to the menu you were in.

### Typing

Wherever you type (a mix's name, a new playlist, a search), the letters sit round a ring with a space at the top.

- **Wheel:** moves round the ring (clockwise goes forward). **OK** types the highlighted character.
- **MENU:** switches between lower case (*abc*), capitals (*ABC*), digits (*123*) and symbols (*#+=*). The mode shows
  above the text. After you type a capital, one MENU press goes straight back to lower case. An empty box starts with a
  capital for the first letter.
- **BACK:** deletes the last character; hold it to delete more. With nothing typed, BACK cancels.
- **Hold OK:** done.
- **Rewind and skip:** move the cursor left and right (hold to keep moving), to type or delete in the middle.
- **Volume buttons:** change the volume, as everywhere else.

### Favourites

`Playlists/Favourites.m3u8` is your favourites list. Like the playing song in the [Now Playing
menu](#now-playing-menu) (MENU, then *Like*); *Liked* there takes it out again. You can also remove songs in the playlist
viewer. The next sync stars or unstars them on the server.

### Podcasts

**Podcasts**, on Home, lists your shows, from `/Podcasts` on the card (the companion puts them there; each show is a
folder of episodes named `<YYYY-MM-DD> <Title>`). The Daily Briefing's folder, `/Podcasts/Daily Briefing`, isn't
listed: the briefing has its own Home item, and it isn't the resume card's last episode either. With no shows it says *No podcasts — subscribe in the Quaver
app*. Podcasts aren't in Music's database, so episodes never show up in Songs, Albums or Shuffle All.

- **Resume card:** at the top, under the big *Podcasts* title, the last episode you played: the show's cover, the
  episode's title, the show's name and the time left, with a thin line for how far you got. Podcasts opens with it
  selected, so one OK carries on with that episode, from its place, in Now Playing. It isn't there when there's
  nothing to resume (no episode played yet, or its file is gone). When you come back from a show's episodes, the
  selection stays on that show.
- **Shows:** each show with the number of episodes you haven't finished (*3 new*: not played yet, started ones included). OK opens it.
- **A show's page:** under its name, the show's cover (rounded like album art; a cover that isn't square is shown whole, centred on a rounded tile) and the start of its description (about four lines, ending in
  *…* if there's more). The page opens on the newest episode; turn the wheel back one click and *About this show*,
  above the episodes, is selected: OK shows the whole description. A show without a description has only the cover
  (and no *About this show*); one without a cover has the description across the page.
- **Episodes:** newest first. Each shows its title and, under it, its date and a mark: *New* (not started),
  *23 min left* (in progress) or *Played* (greyed).
- **OK** plays that episode, on its own: nothing else of the show, and no music, follows it. It starts where you
  left it (a played episode starts again from the beginning). OK on the episode that is already playing just opens
  Now Playing.
- **Hold OK** on an episode: *Mark as played* or *Mark as unplayed* (unplayed makes it *New* again), and
  **Show Notes** if the episode has notes: the show notes in full, in the text viewer. The [Now Playing
  menu](#now-playing-menu) has *Show Notes* too while that episode plays.
- **The text viewer** fills the screen: the title large, the episode's date and length under it, then the text.
  The wheel scrolls it (as lists do, following *Scrolling*), and the volume buttons still work. BACK (or OK) returns
  to where you were, hold BACK goes to Now Playing, MENU opens the Now Playing menu and hold MENU goes Home.
- **Chapters:** an episode with chapters shows the one playing on Now Playing (Line: at the bottom, where a song
  shows *Next · …*; Orbit: under the title, in place of the artist). Prev and Next skip to the previous and next
  chapter instead of another episode: Prev more than 3 seconds into a chapter goes back to its start, as it does for
  songs. Next in the last chapter does what it does without chapters. Holding them still seeks. *Chapters* in the
  Now Playing menu lists them. The episode's place and speed work as for any seek.
- Only audio files are listed: a show's `cover.jpg` and `show.txt`, the episodes' notes (`.txt`) and chapters
  (`.chapters`), other files,
  hidden files (such as the `._` files a Mac leaves) and unfinished downloads (`.part`) aren't. An episode the
  feed gave no date shows none and comes last.
- BACK, hold BACK, MENU, the wheel and the jump buttons work as in the other lists.
- BACK from the shows goes Home, on *Podcasts*. Without a resume card, *Podcasts* opens on the show you were last
  in: BACK on Now Playing, after you picked an episode, returns to *Podcasts* on its show.

Every episode keeps its own place: play music, another episode, or turn the player off, and the episode carries on
from where you stopped it. The place is saved when you stop, pause or skip, when the player turns off, and every
30 s while it plays. An episode counts as played when it ends or when you stop it in its last 30 seconds.
With Repeat on, an episode still plays once.

**Player** carries on with whatever played last: after an episode, that's the episode (at its own place), not the
music you had before. Starting music while an episode plays moves straight on to the music (the episode keeps its
place).

The places are in `/.quaver/podcasts.state`, which the companion reads (see [Files](#files)).

The description and notes are text files the companion writes next to the episodes (UTF-8; a blank line between
paragraphs):

```
Podcasts/<Show>/show.txt                   the show's title, its author, a blank line, the description
Podcasts/<Show>/<YYYY-MM-DD> <Title>.txt   an episode's title, "YYYY-MM-DD · duration", a blank line, the notes
Podcasts/<Show>/<YYYY-MM-DD> <Title>.chapters   one "<start in ms><tab><title>" a line, in order, the first at 0
```

The player reads up to 4000 bytes of a description and 16000 of an episode's notes, and up to 500 chapters.

### Kids Mode

Kids Mode gives a child only the music and podcasts you allowed, with a volume cap, a daily time limit and a
bedtime if you set them. You choose what's allowed, the PIN and the limits in the companion (*Kids Mode* in the
terminal UI, or `quaver kids`); the player also lets you add and remove items itself (below). Leaving Kids Mode needs
the PIN; turning it on doesn't.

**Turning it on.** On Home, keep turning past *Podcasts* (as for *Settings*): *Kids Mode* is the row above
*Settings*, under *Daily Briefing* when there is one. OK on it asks whether to turn it on, with how many playlists,
albums, artists, shows, sounds and mixes are allowed (*Sounds: all*, *Mixes: all* when they all are; a mix counts
only while it's saved): Yes, and Home is the kids Home. Without a PIN set in the companion it says so and stays
off.

**The kids Home.** While Kids Mode is on, Home has:

- **Player**: the card, as usual. Only allowed songs and episodes play, so it only ever shows one of those.
- **Music**: the allowed playlists, albums and artists that are on the card, in one list from A to Z, each with
  what it is under its name (*Playlist*, *Album · Artist*, *Artist*). A playlist opens its songs; an artist opens their
  albums, and an album its songs, as in *Music → Artists*. BACK from there comes back to this list. An artist is
  listed by the name *Music → Artists* has (the album artist).
- **Podcasts**: the allowed shows only, with their episodes as usual. The resume card at the top is there only for
  an allowed show's episode.
- **Sounds**: the allowed sounds only (see [Sounds](#sounds)), with *Timer* but no *About*. In Line it takes a place
  *Music* or *Podcasts* leaves; with both there, it's the first row past them. Allowed sounds keep playing at
  bedtime and after the daily time is used up, and the time they play isn't counted: a child can fall asleep to one.
  Allowed **mixes** come first, as in the grown-up list, but with no *New mix*: OK plays one. A mix plays even if its
  sounds aren't allowed one by one, through bedtime and the daily limit like a sound. A child can't make, change or
  delete one: there's no hold-OK menu, and on its Now Playing the wheel sets only the volume (no sound's level), up to
  Kids Mode's limit. A mix that's deleted or renamed just isn't listed any more. *Sounds* is on the kids Home when a
  sound or a mix is allowed.
- Hidden past *Podcasts*: **Leave Kids Mode**, which asks for the PIN. *Change PIN* is there too, after the PIN.

*Music*, *Podcasts* or *Sounds* is hidden while nothing in it is allowed (or, for *Sounds*, on the card), and the
others move up. With nothing allowed at
all, the card says *Nothing here yet* / *Ask a grown-up* (in Line) and *Leave Kids Mode* is the only row; *Music* also
says *Nothing here yet. Ask a grown-up.* if its items are allowed but none of them is on the card. *Settings*, the
Library, *Daily Briefing*, the Bible and *Kids Mode* itself aren't on the kids Home, and hold OK opens no menu, so
nothing can be deleted or edited. Line, Orbit, light and dark and every accent show the same items.

**Adding and removing on the player.** With Kids Mode off, hold OK on a playlist (*Music → Playlists*), an album or
an artist (in any of Music's lists), a show (in *Podcasts*), or a sound (in *Sounds*): the menu's first row is
**Add to Kids Mode**, or
**Remove from Kids Mode** if it's allowed already. It changes the list at once, and the companion takes the change
into its own list at the next sync (the player writes it to `/.quaver/kids-edits.txt`). An album is allowed with its
album artist, as *Music → Albums* shows it. A sound is allowed by the name *Sounds* shows; when the companion
allows all sounds, each is *Remove from Kids Mode*, and removing one allows the others by name instead. A mix's
menu (hold OK on it in *Sounds*: *Edit*, *Rename*, *Delete*) ends with *Add to Kids Mode* or *Remove from Kids Mode*;
it's allowed by its name, and with all mixes allowed, removing one allows the other saved mixes by name.

### Sounds

**Sounds**, on Home's hidden part between *Daily Briefing* and *Kids Mode*, plays sleep and focus sounds (noise, rain, a fan) that loop without a
break until you stop them or the timer ends. They come from `/Sounds` on the card: the companion puts them there. The
item is only on Home when there's at least one sound.

- **The list:** each sound by name, then *Timer* and *About*. OK on a sound plays it and opens its Now Playing. A
  sound loops with no gap and no click, however long it plays.
- **Timer:** *Off*, *15min*, *30min*, *45min*, *1h*, *1h 30min*, *2h* or *Until 07:00*. OK opens the picker
  (as the Now Playing menu's *Sleep Timer*); hold OK there for Off. It's remembered: the next sound you play starts it.
  Changed while a sound plays, it starts again from now. Over the last minute the sound fades out, then it stops, and
  the player does what its sleep timer does: it turns off, or with a charger or USB in it pauses and turns the screen
  off. The volume is back to what it was the next time you play a sound.
- **About:** the credits and licences of the sounds (`/Sounds/credits.txt`), if the companion wrote them.
- **Now Playing:** the sound's name, the time left on the timer (*Fading out* in the last minute), and *Playing* or
  *Paused*. PLAY pauses and plays, PREV and NEXT change to the previous or next sound, and the wheel and the volume
  buttons set the volume. There's no progress bar and no seeking. BACK goes back to the list; hold MENU goes Home.
  Home's *Player* opens this screen while a sound plays, and in Line Home's card shows the sound
  (*Brown noise*, *Sounds*).

**Mixes.** A mix plays several sounds at once, each at its own level: rain at 30% over ocean waves at 80%, say. Mixes
come first in the Sounds list, then *New mix*. In Kids Mode the allowed ones are there too (see
[Kids Mode](#kids-mode)).

- **Make one:** *New mix*, then *Add a sound*. Pick a sound and set its level with the wheel (0 to 100%, on the
  segmented bar; OK sets it). Add more the same way, up to 6. *Add a sound* on a full mix says so.
- **Sounds that can only be first:** a mix's second and later sounds must be FLAC or WAV. Once a mix has its first
  sound, any other sound in the list is marked *(first sound only)*, and picking it says so.
- **Change it while you make it:** OK on one of its sounds sets its level again; hold OK removes it. *Name* opens the
  keyboard (a new mix is *Mix 1*, *Mix 2*… until you name it; two mixes can't share a name). *Save* keeps it; BACK
  with changes asks *Save this mix?*.
- **Play one:** OK on it. A sound that's gone from the card is skipped, and a message says which.
- **Edit, rename or delete one:** hold OK on it. *Delete* asks first.
- **Now Playing, for a mix:** its name, *Playing* or *Paused*, the timer, the player's *Volume* (in dB, as on Now
  Playing for music), and its sounds with their levels. It opens on *Volume*: the wheel turns the player's volume up
  or down, as the volume buttons do (Sounds' own volume, remembered). NEXT and PREV choose a sound; the wheel then
  turns its level, and the new level is saved to the mix. The volume buttons set the volume whichever row is chosen.
  The timer works as for one sound.
- Home's card shows a mix that's playing, or played last, by its name (*Rainy night*, *Sounds*).

Sounds aren't music: they're not in Music's database (Songs, Albums, Shuffle All), on Music's or Podcasts' resume
card, or kept as the music to resume. They always play at 1x, can't be liked or added to playlists, and aren't
resumed at power on: *Player* opens *Sounds* instead. Playing a sound replaces what was playing; Music's resume card
still has your music.

Your own sounds: put a file in `/Sounds` (FLAC loops without a gap; MP3, Ogg and Opus click once each loop, because
lossy formats can't end exactly where they begin). A number and a space at the start of the name sort it and aren't
shown: `05 My rain.flac` shows as *My rain*.

### Play history and scrobbles

*Settings → Advanced → Playback Settings → Logging* (`play log`) is on by default. The player writes each song you play to
`/.rockbox/playback.log`, and the companion sends these to the server as scrobbles at the next sync. Podcast episodes
(anything under `/Podcasts`) and sounds (`/Sounds`) are never scrobbled.

### USB

When you plug the player into a computer, it shows **Connected** in your theme's style and colours, and the card
appears as a disk. While the computer copies files to it, the screen says **Transferring**.

When the companion syncs, the screen follows the sync:
- **Syncing**: the song being copied, how many files are done, and the progress (Line's bar, Orbit's ring).
- **Updating firmware**: a firmware install, with its step and progress, for example the automatic update before
  a sync (then *Syncing*).
- **Paused**: for example while a sync waits for a firmware update to install.
- **Sync complete** with a check mark. The companion ejects the card when it's done (*Eject when done* in **Device
  settings**, on by default), and once the computer has ejected it the line under it says *Safe to unplug*. Until
  then (*Eject when done* off, or the eject failed) it says *Eject on your computer, then unplug*. Ejecting
  unmounts the card and ejects its media, as Finder does; the player stays connected on this screen until you unplug
  it. On Linux the companion does the same (`udisksctl unmount`, then udisks' eject) and doesn't power the drive
  off: powering off looks to the player like the cable coming out, and it would go back to Home.
- **Sync stopped** with a **!**: the companion's reason, for example that it can't reach the music server.

Ejected without a sync result to show (for example in Finder), the screen says **Ejected**, *Safe to unplug*.

If the companion stops reporting for 30 seconds while it's preparing or syncing, the screen goes back to
**Connected**. **Paused**, **Sync complete** and **Sync stopped** stay until you unplug. The next time you plug in, it
starts at **Connected** again. Unplug once the screen says *Safe to unplug*: before the computer has ejected the card,
unplugging can damage what's on it.

While something is happening (the companion preparing, syncing or paused, or the computer copying files to the
card, for example a firmware update), the screen stays on so you can see the progress. Once the sync is complete or
stopped, the card is ejected, or nothing has been written for 30 seconds, the screen goes off after the usual
*Screen → Timeout*. Charging only (no card on the computer) is unchanged.

After a firmware update over USB, **restart the player** (hold power to switch it off, then on). Until then it keeps
running the old firmware, and the theme it loaded at start-up stays in memory. Rockbox only re-reads theme files at
start-up or when you change the theme. So a theme fix in the update doesn't show yet.

## Device checklist

Run through this after installing a new release on a real player. Restart the player first (see [USB](#usb)).
✅ means it passed.

| # | Check | How | Pass |
|---|-------|-----|------|
| 1 | Clean install boots into the theme | Card with no `.rockbox/`: extract the release zip, boot. You should see **Line Dark** and the Quaver Home (the card, Music and Podcasts) with no setup. *Player* opens Music. | |
| 2 | Appearance switching | *Settings → Appearance → Light / Dark*: Light, then Dark. *Theme*: Line, then Orbit again. Each change applies at once. With *Light / Dark* Scheduled, set *Dark from* to the next half hour (the times go in 30-minute steps) and wait for it: the switch comes within half a minute. | |
| 3 | Database builds after a sync | On a new card: *Music*, Yes to *Initialize Now*, wait for the progress; *Artists* then lists every artist once. Sync more songs, eject, boot: they appear without *Initialize Now*. | |
| 4 | Recently Added matches Navidrome | Compare *Music → Recently Added* with Navidrome's *Recently Added* albums. The order should match. | |
| 5 | Album art | Play a synced album. Now Playing shows its cover. An album without art shows the note tile. | |
| 6 | Playlists play | *Music → Playlists → a synced playlist → Play*; *Music → Favourites → a song* plays your favourites. | |
| 7 | Favourites reach Navidrome | Add a song to *Favourites* on the player, sync. The song is starred in Navidrome. | |
| 8 | Scrobbles | Play a few songs to the end, sync. They appear in Navidrome's play history. | |
| 9 | Update keeps settings | Change a setting (for example Light), update the firmware with `quaver install` or by extracting a newer zip. The setting, database and bookmarks are still there, and `.rockbox/quaver.version` shows the new version. | |
| 10 | USB screen | Plug into a computer. The themed *Connected* screen appears and the card mounts. Copy a big file in Finder: *Transferring* with moving dots. Run a sync with the companion: *Syncing* with the song, files and progress moving, then *Sync complete* with a check mark. Pause it (or install firmware while it syncs): *Paused*. Turn the Wi-Fi off and sync: *Sync stopped* with the reason. Unplug and plug in again: *Connected*, not the old result. | |
| 11 | Hold BACK | Play a song first. From *Music → Artists*, Home, *Settings*, a setting's value list (*Screen → Timeout*: unchanged) and the file browser, hold BACK: Now Playing opens. | |
| 12 | Now Playing menu | Play a song. On Now Playing, press MENU: Shuffle, Repeat, Speed, Like, Add to Playlist, Sleep Timer and Playing Next, in the theme's list style. OK on Shuffle and Repeat changes the value in place; OK on Speed opens the speed picker. OK on Sleep Timer: the round picker at Off; turn to 30min and press OK: the row shows *Sleep Timer: 30min*, and *Settings → Advanced → General Settings → Startup/Shutdown* shows *Cancel Sleep Timer* counting down. *Like*: *Liked*, and after a sync the song is starred in Navidrome; *Liked* again: unstarred after the next sync. *Add to Playlist → New Playlist…*, type a name: the playlist is in *Music → Playlists* with the song. *Playing Next*, OK on another song: it plays, on Now Playing. From *Music → Artists*, MENU, *Playing Next*, hold BACK: Now Playing. BACK closes the menu. Hold OK on Now Playing opens it too. | |
| 13 | Wheel volume | On Now Playing, turn the wheel: the volume changes and the song keeps playing. | |
| 14 | Jump letter | In *Music → Artists* (30+ artists), spin the wheel fast: a large letter shows and goes after about half a second. | |
| 15 | Orbit arcs | Restart the player after installing. *Theme*: Orbit, Dark then Light. **Lists:** in *Music → Artists* (and a folder with one or two items), select the first item, the second, one in the middle, the second-last and the last, then (with *List Wraparound* On) scroll past the end so it wraps. The thin arc down the left side is unbroken each time, including where the missing neighbours above the first item and below the last would sit. **Now Playing:** play a song and watch the ring for a minute, then pause and look again. Do the same on a track over 72 minutes (a mix or audiobook) past its 72nd minute (hold Next to seek there). The ring has no gaps or cut edges: the progress arc runs unbroken from 12 o'clock to the round white knob, and the rest of the ring is an even dim grey. Compare with `docs/quaver/screenshots/orbit/list-arc-dark.png` and `ring-progress-dark.png`. | |
| 16 | Resume after power-on | Play a song for a minute, hold power to turn off, turn on. Now Playing opens at the same song and position. | |
| 17 | Settings are kept | In *Settings → Behaviour* and *Sound*, change Screen → Timeout, Power & battery → Auto Power Off, Volume Limit, EQ Preset (Bass) and Crossfade. Turn off and on: each shows the new value, and *Advanced* shows the same values. | |
| 18 | BACK | Turn the player on while a song was playing: Now Playing. BACK: Home. *Player*, then BACK: Home. *Music → Artists*, an artist, an album, play a song, then BACK four times: the album, the artist, *Artists* and *Music*, each on the item you opened. *Settings → Advanced → Files*, a folder, BACK twice: *Advanced*, on *Files*. Nothing restarts the player. | |
| 19 | Scrolling | On a new card (Line). In *Music → Artists*, turn the wheel clockwise: the highlight moves down, to the next artist. *Theme*: Orbit: the same. On Line's Home, clockwise moves the highlight down (card → Music → Podcasts, and on to Settings), with either setting; on Orbit's Home, clockwise turns the ring as in its lists. *Settings → Behaviour → Lists & scrolling → Scrolling* opens on Standard; pick Natural: clockwise moves the highlight up at once (the list moves with the wheel). Change the theme to Line and back, then turn off and on: still Natural. Pick Standard again. On Now Playing, clockwise still turns the volume up. **List Wraparound:** Off, the highlight stops at the first and last artist; On, it goes round. | |
| 20 | Power button | *Settings → Behaviour → Power & battery → Power Button* shows *Screen Off and Lock*. Play a song. Press POWER: the screen goes off. Turn the wheel and press OK and BACK: nothing happens, and the screen stays off. Press the volume keys: the volume changes, and the screen stays off. Press POWER: the screen comes on and shows what it did before. Set *Turn Off Screen*: POWER turns the screen off, and any button turns it on. Set *Lock Buttons*: POWER shows *Buttons Locked*, and the wheel does nothing until POWER again. With each setting, hold POWER: the player turns off. Turn it on: the setting is kept. | |
| 21 | MENU and hold OK | In *Music → Artists*, on the third artist, press MENU: the Now Playing menu; BACK: the same artist. Hold OK: the context menu. In *Settings → Behaviour*, MENU, then BACK: the same item. In *Settings → Appearance → Colours* and *Settings → About*, MENU, then BACK: the same screen. In *Settings → Behaviour → Screen → Timeout*, move to another value and press MENU: *Cancelled*, then the Now Playing menu; BACK: *Behaviour*, and *Screen → Timeout* still has its old value. Move again and hold MENU: Home, value unchanged. Hold MENU in *Music → Artists*, in *Settings → Behaviour*, in *Colours*, in *About*, on Now Playing, and in the Now Playing menu opened from each of those: Home each time. Hold MENU at Home: Home stays. With nothing playing (a new card, before you play anything), MENU shows only Shuffle, Repeat, Speed and Sleep Timer. | |
| 22 | USB identity (macOS) | On a Mac with *Allow accessories to connect* on *Ask for new accessories* (System Settings → Privacy & Security). Plug the player in and out 5 times, into the same port and then another one, waiting for the card to mount each time; once holding any button as you plug it in (charging only, no card on the Mac). macOS asks *Allow accessory to connect?* at most once (the first time). On Linux, `lsusb -v -d c502:0023 \| grep iSerial` shows the same 33-character serial each time. A different card gives a different serial, so macOS asks once for it. On Windows, after turning *USB HID* or *USB audio* on or off, the old driver may stay bound to the player (the serial no longer changes with them): remove the device in Device Manager and plug it in again. | |
| 23 | Safe to unplug | Sync with the companion, *Eject when done* on (the default): *Sync complete*, then *Safe to unplug* once the card disappears from the Mac. Turn *Eject when done* off (**Device settings**) and sync again: *Sync complete* with *Eject on your computer, then unplug*; eject in Finder: *Safe to unplug*. Plug in, don't sync, eject in Finder: *Ejected*, *Safe to unplug*. | |
| 24 | Database survives reboots | After *Initialize Now*, reboot three times, plug USB in and out, and browse *Music* in the first minutes after each boot, while it adds new songs: *Music* and its rows may show *Committing database* with a progress bar first, then open; *Artists* lists each artist once and nothing says *Database is not ready* | |
| 25 | Music without the database | Delete `.rockbox/database_*.tcd` with the player off, turn it on and open *Music*: *Database is not ready / Initialize Now*. Yes: *Building database… N found*, then *Committing database*. Press BACK and open *Music* again during it: the progress shows again, never the question. When it's done, *Music → Songs* lists every song once. Meanwhile *Settings → Advanced → Files → Playlists → Favourites.m3u8* plays. A favourite whose file is damaged (it ends as soon as it starts) shows *Can't play these songs* once instead of flicking between songs, with Repeat on. | |
| 26 | First press when the screen is off | *Power Button*: Turn Off Screen. In *Music*, with the highlight on *Artists*, press POWER, then OK: the screen comes on and *Music* still shows (OK again opens *Artists*). Do the same in *Settings* and in the Now Playing menu (MENU on Now Playing). Let the screen go off by itself in *Music* and hold MENU: the screen comes on, and you stay in *Music*. Play a song; on Now Playing, press POWER, then OK: the song pauses straight away (the screen comes on too); OK again plays it. In *Music* with the screen off, press the volume buttons: the volume changes. | |
| 27 | Screen stays on over USB | *Screen → Timeout*: 10 seconds. Plug in and sync with the companion: the screen stays on through *Syncing* (a minute or more), and while *Paused* for a firmware install. After *Sync complete* and *Safe to unplug* it goes off about 10 s later. Plug in again without syncing: it goes off after 10 s. Copy a big file in Finder: it stays on while it copies and goes off about 40 s after the copy ends. Plug in holding a button (charging only): it goes off after 10 s. Set *Screen → Timeout* back | |
| 28 | Orbit indicators | *Theme*: Orbit, Dark. Play a song that isn't in Favourites: bottom left a grey heart, bottom right two grey icons (shuffle, repeat). MENU → *Shuffle*: OK, BACK: the shuffle icon turns the accent colour. MENU → *Repeat*: OK (All), BACK: the repeat icon is coloured; again (One): the icon changes to one loop with a 1; again (Off): grey. MENU → *Like*: OK, BACK: the heart fills in the accent colour at once; *Liked* again: grey. Next song and back: still right. Sync a favourite from the server, unplug: its heart shows filled. Do it again in Light and with another colour. MENU still opens the menu; the icons never cover the ring or a long title. | |
| 29 | Orbit sleep timer | *Theme*: Orbit, Dark. Play a song: nothing next to the heart. MENU → *Sleep Timer*: OK five times (1:15 hr), BACK: next to the heart *1h 15min*. MENU → *Sleep Timer* until *Off*: the text goes. Set 15 min and wait: *15min*, *14min*, … down to *1min*, then seconds, *59s* … (the player then turns off). Do it again in Light and with another colour. The text never covers the ring. | |
| 30 | Line Now Playing | *Theme*: Line, Dark. Play a song: the time in big digits with "/ length" after it, and 20 segments under it, filling in the accent as the song plays (hold Next to seek: they follow). A song without art shows the orange tile, one with art its cover with rounded corners. A long title scrolls. Bottom: a grey heart, "Next · <song>", grey shuffle and repeat. Turn the wheel: the volume in dB and the segments filled up to it; stop, and the time is back after two seconds with nothing left over. MENU → Shuffle, Repeat (All, then One), Like, Sleep Timer: each icon turns the accent colour at once (One has a 1), and the time left shows by the heart. Turn the player off and on: it resumes into this screen and plays. Do it again in Light and with another colour. | |
| 31 | Line lists | *Theme*: Line, Dark. Open *Music*: "Music" large with its icon above *Shuffle All*, which is in the middle in the accent colour, larger, with no bar. Turn the wheel down: the list moves and the item you're on stays in the middle; at the third item the name moves into the header as "MUSIC". Go to *Favourites*, the last item: *Jump to top* with an arrow shows below it. Turn on, three slow steps: *Jump to top* is in the middle in the accent colour, *Favourites* above it; OK: back at *Shuffle All*. Turn up three slow steps: *Jump to bottom* in the middle, "Music" above it; OK: *Favourites*. Open an album: grey track numbers before the titles; a long title scrolls. Open *Settings*: the same look. Do it again in Light and with another colour. | |
| 32 | Line Home | *Theme*: Line, Dark, then Light, with *Scrolling* Standard and then Natural. At Home with nothing playing: the note tile, *Nothing playing / Pick something in / Music or Podcasts*, empty segments, then *Music* and *Podcasts*; no *Settings* and no *Library*. Turn the wheel clockwise: the accent border moves from the card to *Music* and *Podcasts*, and nothing else changes. Spin fast: it stops at *Podcasts*. Pause, then three slow clicks on: *Music* and *Podcasts* slide up under the card (the card stays; they fade out at its lower edge, no hard cut through their borders), uncovering *Settings*, which has no border and its name in the accent colour. More clicks: it stays. One click back: they slide down, *Podcasts* selected. Back at the card, more clicks up stay there. OK on each: Now Playing (or *Music* with nothing to resume), *Music*, *Podcasts*, *Settings*; BACK from *Settings* shows Home slid up, on *Settings*, without a flicker. *Music* has no *Podcasts* row (its last row is *Favourites*). Play a song with a cover, hold MENU: its cover with rounded corners, title, artist, album, and the segments filling as it plays; slide to *Settings* and back while it plays: the song doesn't skip or restart. A song without a cover shows the tile. Do it with two other colours. *Theme*: Orbit: Home is a ring of *Player*, *Music*, *Podcasts* and *Settings*. | |
| 33 | Podcasts | Make `/Podcasts/<Show>/2026-03-01 First.mp3` and `2026-03-02 Second.mp3` by hand (any songs, renamed), boot. Home → *Podcasts*: the show with *2 new*; open it: *Second* above *First*, each *New*. Play *Second* for a minute, then play an album: back in *Podcasts* it says *… min left*; OK resumes it where you stopped. Turn the player off and on, play music, then *Second* again: same place. Let an episode end (or skip to its last 30 s and stop): *Played*, greyed, and it doesn't repeat. Hold OK: *Mark as unplayed* makes it *New*. Check `/.quaver/podcasts.state` on the card: one line per episode, `path⇥position_ms⇥length_ms⇥played`. In Line and Orbit, Light and Dark. | |
| 34 | Speed | Play a podcast episode. MENU: *Speed: 1x* below *Repeat*. OK: the speed picker, full screen in the theme, *1x* large with *PODCAST SPEED* under it (Orbit: a ring of ticks; Line: segments). Turn the wheel clockwise: 1.25x, 1.5x …, stopping at 2.5x (ring or bar full); anticlockwise stops at 0.5x. Volume buttons change the volume. Pick 1.5x and press OK: back in the menu, *Speed: 1.5x*, and the voice is faster at the same pitch, with no gap or restart. BACK: *1.5x* in the accent left of shuffle (Line) or above shuffle and repeat (Orbit). Now play a song from *Music*: it plays at 1x from its first second, nothing shows by shuffle, and MENU → Speed says *1x* with *MUSIC SPEED* in the picker. Set music to 0.75x. Play the episode again: 1.5x at once; the song again: 0.75x at once; no gap either way. Open the picker, turn, press BACK (and again with MENU): unchanged. Open it, hold OK: that kind is 1x, the other unchanged. Open it, hold MENU: Home. Do it in Line and Orbit, Light and Dark, and with another colour. With the episode playing at 1.5x, turn the player off and on: with nothing playing yet, MENU → Speed says 1.5x (*PODCAST SPEED*); resume: the episode plays at 1.5x where it was. Do the same with a song at 0.75x. After updating from a version with one speed: that speed is the music speed, podcasts 1x. *Settings → Advanced → Sound Settings → Timestretch* off: Speed shows 1x; OK on Speed while playing: *Please reboot to enable*; after a restart Speed works again. | |
| 35 | Show page and notes | Next to the show of row 33 put a `cover.jpg`, a `show.txt` (`My Show`, `Me`, a blank line, then a description of a few long paragraphs) and `2026-03-02 Second.txt` (`Second`, `2026-03-02 · 12 min`, a blank line, then several paragraphs of notes, one long link without spaces). Open the show: the cover and four lines of the description ending in *…* above *Second*, which is selected. Turn back one click: *About this show* selected (*OK to read it all*); OK: the whole description, the wheel scrolls it; BACK: *About this show* again. Hold OK on *Second*: *Show Notes* under *Mark as played*; OK: the notes, under the title and *2026-03-02 · 12 MIN*, the link broken across lines; BACK: the menu; hold BACK in the notes: Now Playing. Hold OK on *First*: no *Show Notes*. Play *Second*, MENU: *Show Notes* at the end; OK, then hold MENU: Home. Play a song, MENU: no *Show Notes*. Remove `show.txt`: only the cover, no *About this show*; put it back and remove `cover.jpg`: the description across the page. No `.txt` file shows as an episode. *Scrolling* Natural and Standard; Line and Orbit, Light and Dark, and one other colour. Play a song throughout: opening the show and the notes doesn't stutter or restart it. | |
| 36 | Chapters | Next to `2026-03-02 Second.mp3` (row 33; at least 4 minutes long) put `2026-03-02 Second.chapters` with four lines, a tab between the numbers and the titles: `0 Intro`, `60000 Part one`, `120000 Part two with a long title that scrolls`, `180000 Wrap-up`. Play *Second*: *Intro* at the bottom of Now Playing (Orbit: under the title). Next: 1:00 and *Part one*; Next, then Prev at once: *Part one* again; wait 5 s, Prev: 1:00 again. Hold Next: seeks, as before. MENU: *Chapters* after *Show Notes*; OK: the four chapters as *0:00 Intro*, *1:00 Part one*…, on the one playing, marked *Playing*; OK on *Wrap-up*: Now Playing at 3:00. Next there: as without chapters. Pause at 3:10, play an album, then *Second* again: it resumes at 3:10, at the podcast speed. Play *First* (no chapters): Prev and Next as before, no *Chapters* in the menu, nothing at the bottom. No `.chapters` file shows as an episode. Line and Orbit, Light and Dark. | |
| 37 | Show page cover | Give three shows a `cover.jpg` of different shapes: square, wide (16:9) and tall (1:2), one of them tiny (40 px) and one huge (3000 px). Open each show: the whole cover, rounded corners with no box around them, the wide and tall ones centred on a rounded tile; the top of the cover is never cut off. Same after turning back to *About this show* and forward, after closing the description (BACK), and after playing an episode and coming back from Now Playing. Line and Orbit, Light and Dark, and one other colour. | |
| 38 | Battery care | With the battery over 65%, note *Settings → Behaviour → Power & battery → Battery Care → Status*'s PMU. Plug into a **wall charger**: *Charger bit: on*, and a charge current on an AXP192. Set *Charge Limit* to 60% and open *Status*: within 10 s *Paused to measure*, *Charger bit: off*, *Charge current* near 0 mA (AXP192), *not charging*. After 10 minutes, *Holding*. Unplug for 10 s and plug in with *Charge Limit* Off: it charges. Hold again, then turn the player off while plugged in, and on: *Charger bit: on* at first. Over USB, with the limit on and over it: *Battery care: holding at 60%*. `/.quaver/battery-care.log` has the switches. | |
| 39 | Daily Briefing on Home | Sync with the briefing on (or put `/Podcasts/Daily Briefing/2026-12-17 Daily Briefing.mp3` on the card by hand, a few minutes long), turn the player on. *Theme*: Line, Dark. At Home: *Player*, *Music*, *Podcasts*. Turn to *Podcasts*, pause, three slow clicks on: *Music* and *Podcasts* slide up under the card and *Daily Briefing* (bordered in the accent, a sun) and *Kids Mode* (footprints) come up together. One click on: *Kids Mode* in the accent border, *Daily Briefing* with a plain one. One more: the rows move up one, *Kids Mode* and *Settings*, *Settings* in the accent; more clicks stay. Back: *Kids Mode*, then the rows move down to *Daily Briefing*; one more: they slide down to *Podcasts*. Slide up again and press OK on *Daily Briefing*: Now Playing with the briefing (its cover, *1/1*), from the start. Play a minute, BACK: Home, slid up, on *Daily Briefing*. Open *Podcasts*: no *Daily Briefing* show, and the resume card (if any) isn't the briefing. Play a podcast episode, then Home → *Daily Briefing*: it goes on where you left it. MENU → *Speed*: *BRIEFING SPEED*, 1x; pick 1.5x: *1.5x* shows on Now Playing. Play a podcast episode: its own speed (not 1.5x); a song: the music speed. Back to *Daily Briefing*: 1.5x again. Turn off and on: still 1.5x for the briefing. With a `briefing-next.m3u8` (see [Daily Briefing](#daily-briefing)), let the briefing play to its end: the next track plays at its own speed. Put a second briefing named for a later day next to the first: OK plays the later one. Delete the folder over USB, unplug: Home has no *Daily Briefing*, and the slide brings up *Kids Mode* and *Settings*. *Theme*: Orbit, Light and Dark: *Daily Briefing* on the ring between *Podcasts* and *Kids Mode*, OK as above. Line Light too, and one other colour. | |
| 40 | Kids Mode | On the computer: a PIN, one album, *volume -30*, *daily 2*, no bedtime; sync. Play a song that isn't allowed. Home's hidden *Kids Mode*, *Turn On*, Yes: Home, and the song stops. *Player*: it doesn't play. Play a song from the album: the volume stops at -30 dB. Turn off and on: still in Kids Mode. After 2 minutes of playing: it pauses, *That's all for today*. OK: the dial; turn the wheel both ways, past 0: the highlight keeps up, a digit a click. A wrong PIN: the dots shake, *Try again*; five: *Wait 0:59*. Then the right PIN, *+15 min*: the song goes on. On the computer, set *bedtime* from an hour ago to an hour from now and sync: playing shows *It's bedtime*; the PIN allows it. *Leave Kids Mode*, the PIN, *Leave Kids Mode*: *Kids Mode is off*, and the volume goes past -30 dB. | |
| 41 | Kids Mode Home and the quick add | On the computer: a PIN, one playlist, one album, one artist, one show; sync. *Theme*: Line, Light. With Kids Mode off, open *Music → Artists*, hold OK on an artist that isn't allowed: the menu's first row is *Add to Kids Mode*; OK: *Added to Kids Mode*. Hold OK again: *Remove from Kids Mode*. Do the same on an album (*Music → Albums*), a playlist (*Music → Playlists*) and a show (*Podcasts*, hold OK on the show). Then Home, turn past *Podcasts*: *Kids Mode* (footprints) between *Daily Briefing* (if any) and *Settings*; OK, *Turn On*, Yes: Home is *Player*, *Music*, *Podcasts*, and turning past *Podcasts* slides up *Leave Kids Mode* (an arrow, its name in the accent) alone. *Music*: the allowed playlist, albums and artists, A to Z, each with *Playlist*, *Album · artist* or *Artist* under it, including the ones added on the player. OK on the artist: their albums, then songs; BACK, BACK: this list; BACK: Home. OK on the playlist: its songs; a song plays. *Podcasts*: the allowed shows only. Hold OK anywhere: no menu. *Leave Kids Mode*: the PIN dial; the right PIN, then *Leave Kids Mode*: *Kids Mode is off*, the full Home. On the computer, allow nothing (keep the PIN), sync, turn Kids Mode on: the card says *Nothing here yet* / *Ask a grown-up*, with no rows; turning past it: *Leave Kids Mode*. Allow only a show: Home is *Player*, *Podcasts*. Repeat in Line Dark, Orbit Light and Dark (the same items on the ring) and one other colour. Sync: the companion has the adds and removes made on the player (`/.quaver/kids-edits.txt` is gone). | |
| 42 | Kids Mode: change the PIN | Home's hidden *Kids Mode*, *Change PIN*: the current PIN, then two different new ones: *PINs differ*. Then the same one twice: *PIN changed*. Turn Kids Mode on, and turn off and on: the old PIN says *Try again*, the new one leaves. Sync with the updated companion: the new PIN still works. | |
| 43 | Sounds | Put `01 Brown noise.flac` and `02 Rain.flac` (loops of at least 30 s; any test tone will do) and a `credits.txt` (`About Sounds`, `Quaver`, a blank line, then a line per sound) in `/Sounds`, turn the player on. *Theme*: Orbit, Dark: *Sounds* on the ring between *Daily Briefing* (or *Podcasts*) and *Kids Mode*, with a waveform icon. OK: the big title *Sounds*, *Brown noise*, *Rain*, *Timer: Off*, *About*. OK on *Brown noise*: *SOUNDS*, *Brown noise*, *Timer: Off*, *PLAYING*. Listen across several loops, with headphones, at a quiet volume: no gap or click where it starts again. The wheel and the volume buttons set the volume; PLAY pauses and plays; NEXT: *Rain*; PREV: *Brown noise*; holding them doesn't seek. BACK: the list, on *Brown noise*. *Timer*: OK, turn to *15min*, OK: *Timer: 15min*; on Now Playing *Timer: 14min left*, counting down. In the last minute: *Fading out*, the sound fades to silence; at 0 the player turns off (on battery) or pauses with the screen off (on a charger). Turn it on: the volume is what it was before the fade, *Player* opens *Sounds*, the timer is still *15min*. *Until 07:00*: Now Playing shows the hours left until 7 in the morning. Hold OK on the picker: *Off*. *About*: the credits; BACK: the list. Play a sound, then Home → *Music*: no sound in Songs or Albums, and the resume card is the music from before; Home → *Podcasts*: the resume card is an episode, not a sound. Play a song after a sound: MENU → *Speed* is the music speed; with a sound playing there's no Speed, *Like* or *Add to playlist*. Delete `/Sounds` over USB, unplug: no *Sounds* on Home. *Theme*: Line, Dark: turn past *Podcasts* (slowly, as in row 39): *Daily Briefing* and *Sounds* (a waveform) come up together; on: *Sounds* in the accent; on: the rows move up one, *Sounds* and *Kids Mode*; on: *Kids Mode* and *Settings*. OK on *Sounds* as above. Line and Orbit, Light and Dark, and one other colour. | |
| 44 | Sounds in Kids Mode | Sounds as in row 43, at least three. On the computer: a PIN, *allow sound Brown noise* only (nothing else), *daily 1*, a bedtime from an hour ago to an hour from now; sync. *Theme*: Line, Dark. With Kids Mode off, *Sounds*: hold OK on *Pink noise*: *Add to Kids Mode*, OK: *Added to Kids Mode*; hold OK on *Brown noise*: *Remove from Kids Mode*; BACK. Home's *Kids Mode*, *Turn On*: the question says *Sounds: 2*; Yes. The kids Home: the card and *Sounds* as its first row (no *Music*, *Podcasts*). *Sounds*: *Brown noise*, *Pink noise*, *Timer*, no *About*. Play *Brown noise*: it plays although it's bedtime, and after two minutes it still plays, with no *That's all for today*; NEXT: *Pink noise*. Play an allowed song (allow one album too): bedtime stops it. Leave Kids Mode; on the computer *allow sounds* (all), sync; *Sounds*, hold OK on one: *Remove from Kids Mode*; OK; the others are still allowed (turn Kids Mode on: *Sounds* lists them, not that one). Orbit Light and Dark: *Sounds* on the kids ring. Sync: the companion has the adds and removes. | |
| 45 | A volume for each section | Note the volume, then update. Play a song, an episode, the Daily Briefing and a sound: each starts at the volume you noted. Set a different volume in each: the sound very quiet, the briefing loud. Go round them twice, picking each while the one before plays: each starts at its own volume, and you never hear the end of the quiet one get loud (listen on headphones from the sound to the briefing). Turn off and on, connect USB and unplug: all four are kept. Let the briefing play to its end with something after it: that plays at its own section's volume. Timer *15min* on a sound: in the last minute, while it fades, play a song: the song's volume; play the sound again: the sound's, not the faded one. Kids Mode with *volume -30*: nothing is louder than -30 dB; leave Kids Mode: the sections that were louder are again. | |
| 46 | Messages: toast and panel | *Theme*: Line, Dark. Play a song; on Now Playing open the menu, *Like*: *Liked* slides up from the bottom, stays about a second and slides away. The screen behind comes back as it was, with no flash or blank frame. Do the same at Home, in *Music* and in *Sounds*. Switch to Orbit, Light: the same, in the theme's colours. Load a large playlist: *Loading* is a panel in the middle with a bar in the accent, the rest of the screen dimmed. Hold power to switch off: *Shutting down* is a panel. Turn Kids Mode on and open an empty Podcasts: *Nothing here yet* is a toast, and nothing hangs. The music doesn't stutter while any of them shows | |
| 47 | Yes/no questions | *Theme*: Line, Dark. Play a song. In *Music*, hold OK on a song you can lose: *Show in Files*, hold OK on the file, *Delete*. A panel asks *Delete?* with the file's path (wrapped) and **OK Yes** / **BACK No** under it, over the menu dimmed. Press BACK: the file stays. Again, press OK: *Deleting…* shows and the file goes. Leave a question up through a track change and a minute's turn of the clock: no flicker. Let the screen go dark with a question up, then press a button: the question is back as it was. Switch to Orbit, Light: the same, in the theme's look | |
| 48 | Turning off with the screen off | *Settings → Behaviour → Power & battery → Auto Power Off*: *1 min*. Play a song, pause it at about 1:00 and note the time; wait for the screen to go off by itself (*Screen → Timeout*) and don't touch anything. Within about a minute the player turns off (the shutdown message shows). Turn it on: Home's card shows the same song at the same time, and *Player* carries on from there. Do it again with an episode, with the screen turned off by POWER (*Screen Off and Lock*), and with the *Sleep Timer* (*1min*) while it plays: each turns off and keeps its place. Hold POWER with the screen off while something plays: it turns off, and on again it shows the same place. Put *Auto Power Off* back as it was. | |
| 49 | Mixes in Kids Mode | Sounds as in row 43, and three mixes: *Rainy Cabin*, *Night Train*, *Storm*. On the computer: a PIN, *allow mix "Rainy Cabin"* only (no sounds), a bedtime from an hour ago to an hour from now; sync. *Theme*: Line, Dark. With Kids Mode off, *Sounds*: hold OK on *Night Train*: the menu ends with *Add to Kids Mode*; OK. Home's *Kids Mode*, *Turn On*: *Sounds: 0, Mixes: 2*; Yes. The kids Home: the card and *Sounds*. *Sounds*: *Rainy Cabin*, *Night Train*, *Timer*; no *Storm*, *New mix*, sounds or ⋮; hold OK: nothing. OK on *Rainy Cabin*: it plays although it's bedtime, and still plays a minute later. On its Now Playing NEXT doesn't pick a sound and the wheel sets only the volume; the levels are as saved. BACK, BACK: Home has *Sounds* still. With a daily limit used up instead of the bedtime: it plays, and the time isn't counted. Leave Kids Mode; delete *Night Train*; turn on: *Mixes: 1*, and *Sounds* lists only *Rainy Cabin*. Sync: the companion has *Night Train* (`quaver kids list`). | |
| 50 | Power button double-press | *Settings → Behaviour → Power & battery → Power Button Double-Press* shows *Bluetooth Settings*. In *Music*, press POWER twice quickly: *Bluetooth* opens; BACK: *Music*. Press POWER once: the screen goes off a moment later, not at once. With the screen off press POWER twice quickly: it comes on and *Bluetooth* opens. Hold POWER on Now Playing while a song plays: it stops, and nothing opens. Set each other choice and press POWER twice on Home, in *Music* and on Now Playing: *Turn Bluetooth On/Off* says *Bluetooth: On*, then *Off*; *Play/Pause* pauses and plays; *Sleep Timer*, *Pomodoro* and *Sounds* open over the screen and BACK comes back to it; hold MENU in one goes Home; *Home* goes Home. Set *Nothing*: one press turns the screen off at once, and two do nothing more. Set *Sounds* and turn Kids Mode on: two presses open nothing; set *Play/Pause*: they pause and play a sound. | |

## Companion

The companion is the `quaver` command on your computer. It copies music from a
Navidrome (Subsonic) server onto the player's card, and sends plays and
favourites back to the server.

### Install

macOS (Apple Silicon or Intel) and Linux, through Homebrew. There are two
formulas; install one of them, not both:

```sh
brew install jessejwatson/tap/quaver-beta   # beta: newest companion and firmware, including prereleases
brew install jessejwatson/tap/quaver        # stable releases only
brew services start quaver-beta             # optional: sync whenever the card is plugged in
```

Update the companion with `brew upgrade quaver-beta` (or `brew upgrade quaver`).
The background agent restarts itself as the new version: it checks every
5 minutes and before each sync, and never stops in the middle of a sync (it
finishes first, and starts no new one meanwhile). The log says *upgrade
installed*, then *agent exiting to restart*, and brew services starts the new
version. Before that, the next `quaver`, `quaver sync` or `quaver install`
notices an agent of another version and restarts it for you (*restarting it…*;
it can take 10 to 20 seconds). An agent from before this feature doesn't restart
itself, so after the upgrade that brings it, restart it once yourself. To restart
it at once:

```sh
brew services restart quaver-beta
```

`quaver version` shows the version the agent runs.

To switch, `brew uninstall` one and `brew install` the other.

To build it yourself instead, you need Go:

```sh
cd companion && go build -o quaver ./cmd/quaver
```

### Commands

```
quaver                      full-screen terminal UI
quaver sync [--device PATH | --card NAME] [--dry-run] [--yes]
quaver sync pause|resume|stop [--device PATH | --card NAME]
                            pause, carry on or stop the sync running on a card
                            (stop --force ends a sync that doesn't answer)
quaver sync status [--device PATH | --card NAME]
                            the running sync, or how the last one ended and why
                            (with --card, also for a card that isn't plugged in)
quaver sync status --usb [--device PATH | --card NAME | PATH]
                            the USB status block on the card, decoded: what the
                            player's USB screen reads
quaver agent                background watcher (run by brew services)
quaver install PATH [--force] [--force-stop-sync] [--zip FILE --sums FILE]
                            copy or update firmware onto a mounted card
                            (--zip installs a release zip you downloaded)
quaver status               list detected devices and the last sync, then the
                            known cards that aren't plugged in
quaver cards [list | remove NAME-OR-ID [--yes]]
                            every card this computer has seen; remove forgets
                            one on this computer (see "Cards on this computer")
quaver settings [--device PATH | --card NAME] [list|get|set|discard|...]
                            the player's own settings (quaver settings help; see
                            "Settings from your Mac"), also for a card that
                            isn't plugged in
quaver settings status|pull|push [--device PATH | --card NAME]
                            the companion's settings on the card, shared with
                            your other computers (see "Several computers")
quaver config [list | get NAME | set NAME VALUE]
                            the companion's options on this computer:
                            auto_update_firmware, channel, auto_sync, notify,
                            update_check, podcasts.cache,
                            sync_settings_to_card, sync_about_to_card
quaver podcast search TERMS | add FEED-URL | import FILE.opml | list
               | remove NAME-OR-URL
                            find and subscribe to podcasts (see "Podcasts")
quaver briefing [enable | disable | add KIND | remove ID | move ID POS
                | set ID FIELD VALUE | about | preview | list]
                            the Daily Briefing, a spoken episode made at each
                            sync (see "Daily Briefing")
quaver briefing setup       set up the voice, then the writer
quaver briefing voices [--accent en-GB] [--gender male]
                | voice [setup | set ENGINE [ID] | sample [ID] | cloud azure|google]
                            the briefing's voice (see "The briefing's voice")
quaver kids [status | list | available | allow KIND NAME | remove KIND NAME
            | volume DB|off | daily MINUTES|off | bedtime HH:MM HH:MM|off | pin set]
                            Kids Mode: what a child may play on the player, its
                            limits and the PIN (see "Kids Mode")
quaver sounds [list | on | off | add NAME | remove NAME | folder PATH|off
              | preview NAME]
                            sounds for sleep and focus that loop on the player
                            (see "Sounds")
quaver update-check         check now for a newer quaver
quaver version              this version and channel, the agent, and a newer
                            quaver if there is one
```

### First run

1. Run `quaver`. Open **Servers**, add your server URL, username and password
   (or API key), then test and save. The password or API key goes in the OS
   keychain (service `quaver`). It goes on the card only if you choose to, encrypted (see
   [Passwords and private links](#passwords-and-private-links)). When you edit a server later, leave the password
   blank to keep the saved one.
2. Plug in the card. A card with `.rockbox/` but no `.quaver/` shows up on Home
   as *new card, press enter to set up*. Press enter. In **Set up card**, name the
   card, then choose *Install or update the Quaver firmware…* and *Create the
   Quaver sync settings on this card* (`.quaver/device.yaml`).
3. In **Device settings**, choose the server, libraries, playlists, favourites,
   transcoding, fill, lyrics, art size, reserve space and eject when done.
4. Choose **Sync**. It shows the plan (adds, removes, sizes) and asks before it
   changes anything.

Use `quaver sync --dry-run` to see the plan from the command line without
changing anything.

`--card NAME` works wherever `--device PATH` does: NAME is the card's name (any
case) or its id from `device.yaml` (the first few characters are enough), and
the card is found wherever it's mounted now. `quaver cards` lists the names.

### Cards on this computer

Home lists every card this computer has seen, plugged in or not:

- **Plugged in:** *● connected*, where it's mounted, the last sync and its
  result (*added 12, removed 3*, or *✗ failed: …*), free space and firmware.
- **Not plugged in:** *○ last seen 5 min ago* (or a date), the last sync and its
  result, and *N changes saved for its next sync* when you changed its settings
  meanwhile.

Home updates by itself: plug a card in or unplug it and Home shows it within
about a second, without a key. (It looks at the mount folders, `/Volumes` on a
Mac and `/run/media/<you>`, `/media/<you>` and `/media` on Linux, plus
`watch_paths`, once a second while Home is showing; other screens are left
alone, and Home catches up when you go back to it.) On a Linux server, where
nothing mounts the card, Home mounts it with udisks when the agent isn't
running (the agent does it otherwise). With no card, Home says what it saw
instead: no USB disk at all, or a disk it couldn't mount and the fix (install
udisks2, add the polkit rule; see [INSTALL.md](INSTALL.md#linux-server-headless)).

**Settings while a card is unplugged.** Select the card and press `e` for
*Device settings* (what to sync, podcasts and the rest) or `p` for *Player
settings*. They show this computer's copy, as the card was when it was last
plugged in, with *○ <card> isn't plugged in* at the top. Change them as usual
and save (`w`): the status line says *Saved; applied at the next sync of
<card>*, and the changes show as pending. When the card is plugged in again
(Home, the agent or any `quaver` command sees it) or synced, they're written to
it before anything else, then cleared here:

- device settings to `.quaver/device.yaml`;
- player settings to `.quaver/pending-settings.cfg`, which the player applies
  as usual (see "Settings from your Mac").

The newest change wins: a player setting you also changed on the player after
this computer last saw it keeps the player's value, and the sync says so
("Kept the player's newer Theme (Orbit)").

If the card's `device.yaml` was changed meanwhile on another computer, only the
settings you changed here replace its values; the rest stays as the other
computer left it, and the log says so. In *Device settings*, `x` drops the
changes saved here; in *Player settings*, `x` drops the one on that row. If a
card is unplugged while one of its settings screens is open, saving works the
same way: the change waits for its next sync.

From a terminal, `quaver settings --card NAME set …` does the same for player
settings (see "Settings from your Mac"). A dry run (`quaver sync --dry-run`)
plans with the changes saved here but writes nothing.

**Remove a card.** On Home, select a card that isn't plugged in and press `d`,
then `y`. This computer forgets it, and the changes saved here for it. The card
itself isn't changed: plug it in again and it's back. From a terminal: `quaver
cards remove NAME` (it asks; `--yes` doesn't).

### What a sync does

- **Uploads first.** It sends songs you listened to (from the player's
  playback logs) to the server as scrobbles, then merges favourites and
  playlists both ways. If you changed the same song on both sides, the server
  wins.
- **Copies music** to `Music/<Album Artist>/<Album> (<Year>)/`, with
  `cover.jpg` in each album folder and `.lrc` lyrics if you turned them on.
  Each file's date is set to when it was added to Navidrome, so the player's
  Recently Added matches the server.
- **Writes playlists** to `Playlists/*.m3u8`, including `Favourites.m3u8`.
- **Removes** music and playlists it manages that you no longer selected. It
  never touches files it didn't put there.
- **Shows its progress on the player.** With firmware that has the USB
  status screen, the player shows the sync while it's plugged in: preparing,
  the song and how far it has got, paused, then a check mark when it's done,
  or the problem and what to do if it failed. A stopped sync clears it. This
  is the same progress the terminal UI shows, whether the sync runs in the
  foreground or in the background. Older firmware shows the plain *Connected*
  screen as before.
- **Checks space first.** If everything won't fit, it drops fill albums first.
  If it still won't fit, it stops before changing anything.

A sync can be interrupted (unplugging the card, Ctrl-C) and the next run picks
up where it stopped. Only one sync runs at a time per card.

### Favourites on the player

`Playlists/Favourites.m3u8` on the card is your favourites list. Add or remove
songs on the player, and the next sync stars or unstars them on the server.

- Only songs the companion put on the card can be starred. Others you like on the
  player stay liked there, and the sync warns: *N songs liked on the player aren't
  ones Quaver synced, so they can't be starred*.
- If the server answers but doesn't star a song, the sync warns (*… didn't star
  '<song>', liked on the player*). The song stays liked on the player, and each
  sync tries again.
- If the server doesn't unstar a song, it stays in your favourites.

### Playlists on the player

Playlists edited on the player sync back too. At the next sync, for each playlist the card syncs:

- Songs you added on the player (*Add to Playlist*) are added to it in Navidrome, at the end.
- Songs you took out on the player are taken out in Navidrome.
- Changes made in Navidrome since the last sync are kept as well. The order is Navidrome's, with the songs added on
  the player at the end; reordering on the player isn't sent.
- A song removed in Navidrome isn't put back because it's still on the card. A song you took out on the player is
  taken out in Navidrome, even if Navidrome removed and added it again since the last sync.

A new `.m3u8` in `Playlists/` (*New Playlist…* on the player) is created in Navidrome with the file's name, and is
synced from then on, even if the card syncs only selected playlists. Lines that aren't songs the companion put on the
card are left out (the log says which), and a new playlist with none of those isn't created. A new playlist with the
name of a Navidrome playlist this card doesn't sync isn't sent.

Deleting a playlist's file on the player doesn't delete it in Navidrome: the next sync writes it again. Playlists are
edited only when the card syncs playlists (`playlists: mode` isn't `none`).

The first sync after upgrading from a version without this sends only the songs you added on the player: songs
missing from the card's file aren't taken out in Navidrome, since the companion didn't record what it last wrote.

Only a playlist's owner can change it in Navidrome. If you edit someone else's playlist on the player, the sync skips
just that playlist and finishes the rest. It warns: *Navidrome won't let you edit '<name>' (it isn't yours). Your
changes are kept on the player.* The file on the card keeps your changes, and so do the songs in it. Each sync tries
again, so they go through once the playlist is yours. To give them up, delete the file on the player: the next sync
writes it again from Navidrome.

If Navidrome fails a playlist change for another reason, the sync stops before it rewrites any playlist file, so your
changes are kept, and the next sync tries again.

### Fill

Fill tops up the card with whole albums from your selected libraries, either
the most recently added or a random pick, up to `max_gb`. Fill albums are
swapped for new ones on each sync. Songs you selected yourself are never
removed to make room.

### Podcasts

The companion subscribes to podcasts on this computer, and each card can take
the newest episodes of some or all of them.

```
quaver podcast search TERMS        find shows; lists each one's feed address
quaver podcast add FEED-URL        subscribe to a show by its RSS feed
quaver podcast import FILE.opml    subscribe to every show in an OPML file
quaver podcast list                the shows you subscribe to
quaver podcast remove NAME-OR-URL  unsubscribe (by the show's name or feed)
```

**Search sends your search terms to Apple.** `quaver podcast search` uses
Apple's podcast directory (the iTunes Search API, no account needed). Only
the terms you type are sent: nothing about you, your server or your other
shows. Shows that are only on Apple Podcasts have no public feed, so they
aren't listed. If you'd rather not use the search, subscribe with the feed
address: podcast websites usually link it as "RSS".

`add` reads the feed first, to check that it's a podcast and to get the
show's name. `import` takes the OPML file most podcast apps can export, and
skips shows you already subscribe to. The subscriptions are kept in
`config.yaml`:

```yaml
podcasts:
  subscriptions:
    - title: Cooking Hour
      feed_url: https://example.com/cooking/feed.xml
  cache: false
```

`podcasts.cache` (`quaver config set podcasts.cache true`) downloads new
episodes to this computer in the background, so syncs copy them instead of
downloading them. It's off by default (see "The episode cache" below).

Each card chooses what it takes in the `podcasts:` block of its
`.quaver/device.yaml`:

| Option          | Default | Meaning |
|-----------------|---------|---------|
| `enabled`       | `true`  | the card takes podcasts at all |
| `shows`         | `all`   | `all` your subscriptions, or only the `selected` ones |
| `selected`      | `[]`    | the feed URLs of the shows it takes, when `shows: selected` |
| `keep`          | `2`     | the newest episodes of each show to keep on the card (1 to 50) |
| `remove_played` | `true`  | remove an episode you finished at the next sync; off, it stays until it's no longer among the newest `keep` |

A `device.yaml` with any other value (`shows: some`, `keep: 0`, a `selected`
entry that isn't a feed URL) is refused when the sync loads it.

**What a sync does.** After the music, each sync reads the feeds of the
shows the card takes and brings their newest `keep` episodes to the card:

```
Podcasts/<Show>/<YYYY-MM-DD> <Title>.<ext>    the date is the episode's
Podcasts/<Show>/<YYYY-MM-DD> <Title>.txt      the episode's show notes, as plain text
Podcasts/<Show>/<YYYY-MM-DD> <Title>.chapters the episode's chapters, when it has any
Podcasts/<Show>/cover.jpg                     the show's artwork, like album covers
Podcasts/<Show>/show.txt                      the show's title, author and description
```

- A new episode replaces the oldest one on the card, so each show has its
  newest `keep`.
- **Descriptions.** `show.txt` and the episodes' `.txt` files are the
  feed's description and show notes as plain text (the HTML turned into
  paragraphs, lines and `•` lists), for the player to show. An episode
  without notes has no `.txt`. They're rewritten only when the feed's text
  changes, and removed with their show or episode. Very long notes are
  cut, with "…".
- **Chapters.** An episode's `.chapters` file lists its chapters for the
  player, from the first of these that has them: the feed's chapters file
  (Podcasting 2.0), chapter marks in the MP3 itself, or timestamps at the
  start of lines in the show notes (at least three, in order). An episode
  without chapters has no file. A chapters file that can't be fetched is
  a warning, not a failed sync.
- **Played episodes.** The player records how far you got in
  `/.quaver/podcasts.state`. With `remove_played` on, an episode you
  finished is removed at the next sync and isn't downloaded again. With it
  off, it stays until it's no longer among the newest `keep`. The companion
  only reads that file; the player writes it.
- **Unsubscribed or deselected shows,** and every episode when `enabled` is
  off, are removed from the card.
- **Only Quaver's files are touched.** Quaver changes only the files it put
  in `Podcasts` (they're listed in `.quaver/state.json`). Your own files
  there are never changed or removed, and a show's folder is removed only
  once it's empty.
- **Plan and space.** The plan says how many episodes are added and
  removed (`Podcasts: 4 episodes   Add: 2   Remove: 1`), and
  `quaver sync --dry-run` lists them. Episodes count in the space check
  before fill albums, so fill takes what room is left.
- **No episodes?** When you subscribe to shows but a sync plans none, the
  plan and the result say why, e.g. `Podcasts: none, because podcasts are
  off for this card (…)`, or the card takes only chosen shows and none is
  chosen, or no feed could be read. Each sync also logs a `podcasts
  planned` line in `quaver.log`: the `config.yaml` the subscriptions came
  from, the card's settings, and the feeds and episodes it found.
- **Problems.** A feed that can't be read is a warning: that show is
  skipped this time, its episodes on the card stay, and the rest of the
  sync carries on. A download whose connection drops partway (some hosts'
  networks, Megaphone's among them, do that now and then on long episodes)
  picks up where it stopped, before giving up after a few tries that get
  nowhere. A host that sends nothing for a minute counts as a drop. A
  resume only continues the same version of the file: hosts that insert
  ads can send a different one each time, and then the download starts
  over rather than joining two. With the cache on, a sync that wants an
  episode the agent is still downloading waits for it, unless that
  download has stopped moving. An episode its
  host won't send fails like a song does, as a *Podcast host problem* (the
  feed or episode host, not Quaver), saying what happened: the host refused
  it (with its HTTP status), timed out, dropped the connection partway, or
  couldn't be reached at all. The next sync tries again. `quaver.log` has
  the underlying error and the address the episode link redirected to.
  Quaver asks for feeds and episodes as `Quaver/<version> (podcast
  client)`. Plays of anything under `/Podcasts` are never scrobbled to
  Navidrome.
- **Speed tip.** While the cache is off, a sync that downloaded episodes
  ends with a tip: ``quaver config set podcasts.cache true`` downloads new
  episodes in the background so syncs are faster.

**The episode cache** (`podcasts.cache`, off by default). With it on, the
agent (`quaver agent`, see [Background sync](#background-sync)) checks your
feeds when it starts and then about every hour. It downloads the episodes
each card it knows would take at its next sync: the newest `keep` of the
shows that card takes, minus the ones already on it and, with
`remove_played`, the ones you finished. It learns a card's settings at each
sync, and at each check from the cards plugged in.

- **Where:** `~/Library/Caches/quaver/podcasts` on macOS, or
  `$XDG_CACHE_HOME/quaver/podcasts` (usually `~/.cache/quaver/podcasts`) on
  Linux.
- **Downloads** are written to a temporary file and renamed when complete,
  so a sync never copies half an episode. The agent doesn't start a
  download, or delete an episode, while a sync is copying it.
- **Syncs** copy from the cache. One that isn't there yet is downloaded
  into the cache, then copied; one the agent is downloading just now is
  waited for, so the agent and a sync never download the same episode at
  once. With the cache on, there's no speed tip.
- **Trimming:** after each sync and each feed check, the cache keeps only
  what some card still wants, so it holds a few episodes per show at most.
  A card not seen for 60 days is forgotten. Turning the cache off empties it
  at the agent's next check.
- **Logs:** what the cache does (feeds checked, episodes downloaded or
  trimmed, failures) is logged in `quaver.log`.

#### Podcasts in the terminal UI

Run `quaver` and open **Podcasts** under *Computer* on Home (or press `o`).
It lists the shows you subscribe to, with each one's feed address, under the
*Pre-download episodes on this computer* switch (`podcasts.cache`; space
turns it on or off).

| Key | Does |
|-----|------|
| `/` | **Search**: type a show's name, a topic or a host and press enter. The search runs in the background (a spinner shows meanwhile), and its results list each show's name and author. ↓ moves into the results, and enter subscribes to the selected show; ↑ from the first result goes back to the box. Shows you already subscribe to say *subscribed*. If the search fails, the reason appears under the box: press enter to try again. The terms are sent to Apple, as with `quaver podcast search`. |
| `a` | **Add by feed URL**: paste the show's RSS address and press enter. The feed is read once, to check it and get the show's name. |
| `i` | **Import OPML**: the path of an OPML file (`~/` works). Shows you already subscribe to are skipped. |
| `d` | **Unsubscribe** from the selected show: press `y` to confirm, any other key keeps it. |

Every change is saved to `config.yaml` at once.

Each card's podcast options are in its **Device settings** (`e` on the
card), in the *Podcasts* group: *Podcasts* on or off, *Shows* (every show,
or chosen shows: a checklist of your subscriptions), *Episodes to keep per
show* (←/→, 1 to 20; up to 50 by editing `device.yaml`), and *Remove played
at sync*. Save with `w` or ctrl+s, as for the other settings.

### Daily Briefing

The Daily Briefing is a short spoken episode the companion makes once a day, when
it syncs, and puts in the player's Podcasts. It covers the weather, your calendar, news,
your Instapaper reading list and what the sync put on the card. It's off until
you turn it on.

**In the TUI.** Everything below can also be set in the terminal UI. Press `b`
on Home, or choose *Daily Briefing*. Changes are kept until you press ctrl+s
or `w`, as on the card screens.

- **When:** *Make one when syncing* turns the briefing on or off.
  - *Once per day* is on unless you turn it off: one briefing for each day (see
    *Once a day* below). Off, every sync makes a new one.
  - *Make again now* makes a new briefing with the settings on screen and puts
    it on the card plugged in, in place of the day's. It can take a few
    minutes; you can use the other screens meanwhile.
  - *Covers tomorrow from* is the cutoff hour (←/→; at 24 it always covers
    today). *Time zone* sets the zone.
  - *Scheduled run* is off, or a time to make it at as well (see *At a set
    time* below). space turns it on (06:00) or off, ←/→ move it by a quarter
    hour, and enter lets you type a time (`05:30`, or `off`).
  - *On days* (←/→): every day, weekdays or weekends. Press enter to type
    others: `mon,wed,fri`, `tue-thu`.
  - *Next run* says when the next scheduled briefing is made. It says *none*
    while the briefing is off.
  - The schedule is in this computer's
    [profile](#profiles-each-computers-own-settings), so each computer has its
    own unless they share one. The screen warns you when the
    agent, which makes scheduled briefings, isn't running.
- **Sections:** the sections in order, each with a checkbox (space turns one
  on or off).
  - `a` (or *+ Add a section*) adds one: pick its kind, then fill in its
    settings.
  - enter opens a section: its title, its instruction for the writer, and its
    own settings.
    - **Weather:** the place, or a latitude and longitude.
    - **Calendar:** its ICS links (*+ Add a calendar*; `d` removes one).
    - **News and Instapaper:** the feed, *Say* (headlines, headline and one
      sentence, or summary), *Items, at most*, *Skip topics*, and *Only if
      relevant to me*.
    - **New on your player:** episodes, albums.
  - `[` and `]` move a section up and down; `d` removes it (press `y` to
    confirm).
  - *All new stories* (space) is off unless you turn it on. Off, each news feed
    gives its *Items, at most*, chosen by what you tend to listen to (see *News
    learns what you listen to* below). On, you get every new story from your
    feeds, not just the ones you tend to listen to, so the briefing gets longer.
- **About me:** enter opens a multi-line editor (ctrl+s keeps it, esc leaves it
  as it was). Below it are *Name*, *Commute*, *Leave at*, *Work hours* and
  *Clothing advice*.
- **Writer:** *template (no AI)* or *AI*. For AI: *Where* (local on this
  computer, or a cloud provider), the *Model*, and the server's *Address*.
  - With a cloud provider, the screen says that the briefing's facts and your
    About me are sent to it.
  - *Test the writer* writes a made-up sample briefing with the settings on
    screen (saved or not) and shows how long it took. It needs no network
    unless the writer does.
- **Voice:** choose a voice, the *Engine* (text-to-speech engine) and the
  *Speed* (←/→, 0.5× to 2×), and *Play a sample* to hear it. The voice list
  has every engine's voices, each with its engine, accent and gender. Press `a`
  to show one accent at a time (en-GB, en-AU, …) and `m` to show only men or
  only women. Choosing a voice also chooses its engine. A cloud voice is
  marked ☁. Before one is chosen, the screen says what is sent to whom, and you
  press `y` to agree (see "An Australian voice").
- **After the briefing** (see [After the briefing](#after-the-briefing)):
  - *Then play* (←/→): nothing, music from the card, a podcast episode, or a
    playlist.
  - For music and podcasts, *Picked by* is either AI (the AI writer's model,
    following your rules) or the rules. If the writer isn't AI, the screen
    says the rules will pick. The rules choose the album you've played least
    lately, or the newest unplayed episode.
  - *Rules* opens a multi-line editor for plain-English rules, one per line
    if you like ("Upbeat on weekdays. Never Christmas music outside
    December."). ctrl+s keeps them and saves; esc leaves them as they were.
  - For a playlist, *Playlist* lists the playlists on the card plugged in.
    Press `n` to type a name instead.
  - *Length* (←/→, or enter to type one): one album, 2 albums, 10 songs, 45
    minutes or an hour. For a podcast it's one episode, or episodes for about
    that many minutes. For a playlist it's the whole playlist or a cut of it.
  - *Preview pick* makes the pick now from the card plugged in, with the
    settings on screen, saved or not. It shows what would play next, who
    picked it, and why:
    - the AI's reason;
    - or why the rules picked instead: the writer isn't AI, the AI isn't set
      up, or its answer couldn't be used.
    It writes nothing to the card. At a sync the pick also knows the
    server's play counts and the day's facts, so it may choose differently.
    `r` runs it again.
- **Preview** (or `v`) fetches the facts and writes the script now, with the
  settings on screen. First it lists each section's status: ✓ with its number
  of items, or ! with what failed. A failure caused by having no network says
  *needs a network*, so the preview also works offline. Then it shows the
  script; scroll with ↑/↓, pgup/pgdn, `g` and `G`, and press `r` to run it
  again. Preview makes no audio and changes nothing.

From the command line:

```
quaver briefing enable
quaver briefing set weather place "Newcastle, Australia"
quaver briefing add calendar --calendar https://calendar.example.com/me.ics
quaver briefing add news --url https://www.abc.net.au/news/feed/51120/rss.xml --max 5
quaver briefing preview
```

**Which day.** A briefing made from 18:00 is about tomorrow, and one made
before 18:00 is about today. To change the hour, run `quaver briefing set
cutoff_hour 17`. Times are in your computer's time zone; to use another, run
`quaver briefing set timezone Australia/Sydney`.

**Once a day.** Each day gets one briefing. If the card already has the one for
the day a sync would cover, that sync doesn't make another, and the log says
*Daily Briefing: already made for Fri 18 Dec*. So a sync at 19:00 makes
tomorrow's, and tomorrow's first sync keeps it.

- It goes by what's on the card, so it holds across all the computers you sync
  it with. A briefing that's missing from the card, or was cut short, is made
  again.
- A kept briefing doesn't mention what later syncs add to the card.
- If you change what plays after the briefing, the next sync uses the change
  without making a new briefing.
- With a set time too (*At a set time*, below), the morning's briefing replaces one
  that a sync made the evening before, so you hear the fresher one.

```
quaver briefing make                     make the day's now, without a sync, if it isn't on the card
quaver briefing remake                   make a new one now, in its place (or: make --force)
quaver briefing set once-per-day off     a new one at every sync
quaver briefing set news-all-new on      every new story from every feed (off by default)
```

The player starts a remade briefing from the beginning, and shows it as new.
Eject the card before you unplug it.

**News learns what you listen to.** Each news story is its own chapter, and the
player notes which ones you hear to the end, skip, or go back to. At the next
sync the companion learns from that, and from then on each feed's stories come
best first:
- **What it scores:** the feed, the story's categories, and a few words from
  its headline.
- **What it learns from:**
  - Skipping a story near its start counts against stories like it.
  - Hearing one to the end counts for them, and going back to one counts for
    them more.
  - Stopping the briefing counts neither way.
- **Variety:** about one story in five is one it knows less about, so the news
  doesn't narrow to what you've liked.
- **Repeats:** a story told in an earlier briefing (in the last week) isn't
  told again, and a story that two of your feeds both carry is told once.
- **Where it's kept:** what's learned fades over a month. It's kept on the card
  (`/.quaver/preferences.json`), so every computer you sync with uses the same.

To hear every new story instead, in each feed's published order and however
long that makes the briefing, turn on *All new stories* (`quaver briefing set
news-all-new on`). Your skips are still learned while it's on, so turning it
off later uses them.

**Sections.** They're said in order, and each has an id (`weather`, `news`,
`news-2`, …) that the other commands use:

| Kind | What it says | Settings |
| --- | --- | --- |
| `weather` | The day's summary (low and high, the chance of rain and when, wind, UV), then 6am to 9pm every three hours. From [Open-Meteo](https://open-meteo.com); no account needed | `place` (a name: "Newcastle, Australia"), or `lat` and `lon` |
| `calendar` | The day's events, all-day ones first. Repeating events, moved or cancelled ones and other time zones are handled | `calendars`: one or more ICS links (`https://` or `webcal://`). Google Calendar: *Settings → your calendar → Secret address in iCal format*. Outlook: *Publish a calendar → ICS* |
| `news` | A feed's newest items (RSS or Atom) | `url`, `mode`, `max_items` (5), `skip`, `relevant_only` |
| `instapaper` | Your Instapaper unread list | As for news. `url` is your unread list's RSS link (Instapaper: *Settings → Export → RSS*). `mode` defaults to `one-sentence` |
| `new-on-card` | The episodes and albums this sync added (left out when there are none) | `episodes`, `albums` (both on by default) |
| `url` | Values from any JSON address, or any feed's newest items | [Below](#briefing-sections-from-any-address-or-program) |
| `command` | What a program of yours prints | [Below](#briefing-sections-from-any-address-or-program) |

`mode` is how much of each news item is said:

- `headlines`: the headline only.
- `one-sentence`: the headline and the first sentence of the feed's description.
- `summary`: the article itself, fetched and read. The template writer reads its
  first three sentences; the AI writer summarises it.

Adding a kind whose only section isn't set up yet (the default *weather* with
no place, say) fills that section in rather than adding a second one.

`skip` leaves out items whose title or description mentions any of the words
or phrases: `quaver briefing set news skip sport, celebrity`. `relevant_only`
asks the AI writer to keep only what matters to you, judged from "About me".

```
quaver briefing add KIND [--id ID] [--title T] [--instruction I] [--at POS] [--disabled] [kind flags]
                                 (quaver briefing add KIND -h lists the kind's flags)
quaver briefing remove news-2
quaver briefing move calendar 1  first
quaver briefing set news instruction "skip anything about the stock market"
quaver briefing set news mode summary
quaver briefing set instapaper enabled no
quaver briefing list             the sections and settings
```

**Instructions** are rules in plain English for one section, followed by the
AI writer ("only mention rain if it's over 40%", "group the events into
morning and afternoon"). The template writer, which needs no AI, ignores them.

**About me.** `quaver briefing about` opens your editor (`$EDITOR`) on a
short note about you: what you do, where you go, what to leave out. The AI
writer uses it. `--text "…"` sets it without an editor, and `--show` prints it.
Other details go in your profile: `quaver briefing set profile name Jesse`,
and likewise `commute` (bike, train, …), `commute_time` (07:45),
`work_hours` (08:30-17:00) and `clothing` ("suggest a jacket under 15°C").

**The clothing question.** After a day whose briefing gave clothing advice
("Take a jacket"), the player asks once what it was like: *Too warm*, *Right*
or *Too cold*. It asks the next time you use it, or before the next briefing
plays. Turn the wheel to choose and press OK; BACK (*Not now*) dismisses it. It
doesn't ask while Kids Mode is on. Your answers tune the advice:
- *Too cold* suggests a jacket from a degree warmer, and dressing light only
  when it's a degree hotter;
- *Too warm* does the opposite;
- *Right* keeps it as it is.

The temperatures stay within sensible limits, and a temperature in your
profile's `clothing` ("a jacket under 15°C") always wins. `quaver briefing set
clothing_question off` stops the question; the advice keeps what it has learned.

**Preview.** `quaver briefing preview` fetches everything now and prints the
facts, the script and the show notes. It makes no audio and writes nothing to
the card. `--at "2026-12-17 19:00"` previews a briefing made at another time,
`--writer template` or `--writer ai` picks the writer, and `--json` prints the
facts and script as JSON.

**At a set time.** If the player charges overnight plugged into a computer that
stays on (a home server, a docked Mac), the agent can make the briefing early
each morning and put it on the card, so it's fresh when you unplug:

```
quaver briefing schedule 05:30                  every day
quaver briefing schedule 05:30 --days mon-fri   (also sat,sun, weekdays, weekends)
quaver briefing schedule                        the schedule, the next run, and a briefing waiting for a card
quaver briefing schedule off                    only when syncing again
```

- **Which day.** A scheduled briefing is always about the day it's made: the
  18:00 rule doesn't apply.
- **A card plugged in at that time** gets the briefing straight away, without a
  music sync, and is then ejected as after a sync, so the player says *Safe to
  unplug*.
  - A sync done in the 24 hours before a scheduled run doesn't eject the card.
    It unmounts it, so everything is written and it's safe to unplug, but the
    player stays connected so the run can mount it again. The player says
    *Synced. Safe to unplug. Briefing at 05:30*.
  - At the time, the agent mounts it again, puts the briefing on it and ejects
    it (if *Eject when done* is on, the default).
  - Unplugged meanwhile, it gets the briefing at its next sync that day.
- **No card plugged in at that time:** the briefing is made anyway and kept. The
  first card synced that day gets that one rather than a new one.
- **The computer asleep or off at that time:** the briefing is made when the
  computer wakes, if that's within two hours. If it fails (no network yet, say),
  the agent tries again every five minutes within those two hours.
- **Where to see it.** `quaver agent status` and `quaver briefing schedule` show
  the next run, a briefing waiting for a card, and a run that failed.
- The agent makes scheduled briefings, so it must be running (`quaver agent
  install` on Linux, `brew services start quaver` on a Mac). On a Mac, set it not
  to sleep while on power (System Settings → Battery → Options), or the run
  waits for it to wake.

In `briefing.yaml`:

```yaml
schedule:
  at: "05:30"
  days: [mon, tue, wed, thu, fri]   # leave out for every day
```

**When something fails.** A source that fails (no network, a feed that moved,
an unknown place) is left out of that briefing, with a warning in the sync
log and in `preview`. The rest of the briefing is still made, and a sync
never fails because of the briefing.

#### The briefing's voice

The briefing is spoken on this computer, with no internet service unless you
choose a cloud voice (below). Set it up once:

```
quaver briefing setup
```

This sets up each part in turn, first the voice and then the writer, and
ends with what's ready. `quaver briefing voice setup` sets up only the
voice. It downloads the speech engine and the Kokoro voice, about 150 MB, into
`~/.local/share/quaver/tts`. Kokoro sounds natural. On a small two-core
computer it takes about as long to speak a briefing as to listen to it, and
less on a faster one. The sync waits for it.

**Choosing a voice.** `quaver briefing voices` lists the voices of each
engine, with each voice's accent and gender, and marks the briefing's with
`*`. `--accent` shows one accent (`en-GB`, `en-AU`, `en-US`…) and `--gender`
shows only `male` or `female` voices:

```
quaver briefing voices --accent en-GB --gender male
```

- **kokoro** (the default): natural voices in US and British English. Its
  default voice is `af_heart`. Its British men are `bm_george`, `bm_daniel`,
  `bm_fable` and `bm_lewis`.
- **piper**: much faster and less natural. Its voices are downloaded one at
  a time (~67 MB each) with `quaver briefing voice setup --engine piper
  --voice en_GB-alan-medium`. Its British men are `en_GB-alan-medium` and
  `en_GB-northern_english_male-medium`.
- **say**: the voices that come with macOS, among them the Australian Lee.
  Nothing to download, except for the better voices (below).
- **espeak-ng**: the robotic Linux voice. Install it with
  `sudo apt install espeak-ng`.
- **azure** and **google**: cloud voices, off until you turn them on (below).

**A British man on a Linux server.** Kokoro's British men run on any computer,
a server included, with nothing sent anywhere. George is a good start:

```
quaver briefing voice setup                    Kokoro, once (~150 MB)
quaver briefing voice sample bm_george --out george.mp3
quaver briefing voice set kokoro bm_george
```

On a small two-core server Kokoro takes about twice as long to speak a
briefing as to listen to it: a five-minute briefing takes about ten minutes,
which suits a nightly sync. Piper's `en_GB-alan-medium` is quicker, taking about a
fifth of the listening time, and sounds less natural.

#### An Australian voice

No voice that runs on the computer itself has an Australian man. There are
two ways to get one.

**On a Mac: Lee.** macOS has an Australian man, Lee, and its Premium version
sounds natural. To download it: System Settings → Accessibility → Spoken
Content → System voice → *Manage Voices…* → English (Australia) → *Lee
(Premium)*. Then:

```
quaver briefing voices --accent en-AU          Lee (Premium) is listed under say
quaver briefing voice sample "Lee (Premium)"
quaver briefing voice set say "Lee (Premium)"
```

`say` is only on macOS. The voice settings travel with the card, so if your
Linux server makes the briefing, the server can't speak with Lee. It uses its
own best voice instead (Kokoro's George if it's set up), and the sync log has
a warning.

**On a server: a cloud voice (opt-in).** Microsoft Azure and Google Cloud have
natural Australian men. Turning one on sends **each briefing's script** to
that company to be spoken. The script includes your calendar, the news and
what you've told the writer about yourself. Nothing is sent until you agree on
that computer. Your agreement isn't copied to the card, so each computer asks
for its own.

1. Make an Azure Speech resource and note its key and region, e.g.
   `australiaeast`. For Google, make an API key
   with the Cloud Text-to-Speech API enabled.
2. On the server:

   ```
   quaver briefing voice cloud azure --region australiaeast
   ```

   It shows what is sent and asks you to agree, then asks for the key. The
   key isn't shown as you type it, and it's kept in the keychain (or
   `~/.config/quaver/credentials.json`, readable only by you, where there is no
   keychain), never in `briefing.yaml`. From a script:
   `quaver briefing voice cloud azure --region australiaeast --yes < keyfile`.
3. Choose the voice:

   ```
   quaver briefing voices --engine azure --accent en-AU
   quaver briefing voice sample en-AU-WilliamNeural
   quaver briefing voice set azure en-AU-WilliamNeural
   ```

   With Google: `voice cloud google`, then `voice set google en-AU-Neural2-B`.

If the cloud voice can't be used (no key, not agreed on this computer, or no
network), or fails partway through, the local voice speaks the whole briefing
instead, so the briefing is one voice throughout and its chapters line up.
That's Kokoro's George if Kokoro is set up. The sync log has a warning.
`quaver briefing voice cloud azure --off` withdraws your agreement on that
computer and forgets the key.

To listen to a voice, then choose it:

```
quaver briefing voice sample bf_emma        plays a sample
quaver briefing voice sample bf_emma --out emma.mp3
                                            writes the sample instead of playing it
quaver briefing voice set kokoro bf_emma    the briefing's voice from now on
quaver briefing voice set kokoro --rate 1.1 10% faster (0.5 to 2)
quaver briefing voice                       which voice is used, and whether it's ready
```

`voice sample` writes the sample to a file when this computer has no audio
player.

**If the voice isn't set up.** If the chosen voice can't speak (it isn't
downloaded, for example), the briefing uses the computer's own voice instead:
`say` on macOS, `espeak-ng` on Linux. If the chosen voice is `say` or a cloud
voice, it uses the best local voice instead: Kokoro, then Piper, then the
computer's own. The sync log has a warning. If no voice can speak, no briefing
is made that day, and the sync still succeeds.

**On the player.** The briefing has its own item on Home, **Daily
Briefing**, above *Settings* (in Line's hidden part, revealed by the same
slide: see [Menus](#menus)). OK plays the latest briefing in Now Playing,
with its own cover, from where you left it. It isn't in *Podcasts*. On the
card it's still a folder, `/Podcasts/Daily Briefing`, with one file named
for the day it covers (`2026-12-17 Daily Briefing`). It plays at its own
speed: MENU → *Speed* while it plays sets the *BRIEFING SPEED*, 1x until
you change it, and music and podcasts keep theirs. Its chapters are the
briefing's sections (Weather, Calendar, News…), so Next and Previous chapter
jump between them. Show Notes has the full text with links. Each new briefing
replaces the one before, so there is never more than one. A briefing made
again for the same day replaces that day's episode, unless what it says is
unchanged. The player remembers your place in it like any episode. While a
sync makes the briefing, its progress shows `Briefing: writing…`, then
`Briefing: speaking… 2/5`.

**After the briefing.** When the briefing plays to its end, the player goes
straight on to what the companion chose to follow it. That can be an album,
a playlist or episodes. They play at their own speed (music at the music
speed, episodes at the podcast speed, not the briefing's), and an episode
goes on from where you left it. Now Playing stays open on the new track, and
Home's player and the resume cards follow it. This happens however you
started the briefing (Home's *Daily Briefing*, Home's player, or *Files*). If you
skip, stop or fast-forward to the end of the briefing, it doesn't. If there's
nothing chosen, or none of it is on the card, playback stops at the end of
the briefing as before.

The choice is the file `/.quaver/briefing-next.m3u8` on the card, so you can
also write one yourself. It has one path on the card per line, in play order
(`/Music/Artist/Album/01 Song.mp3`). Lines that start with `#` are ignored.
An optional first line, `#QUAVER-KIND:music` or `#QUAVER-KIND:podcast`, sets
the speed for all of its tracks. Without it, each track's folder decides
(`/Podcasts/` is the podcast speed).

Example `briefing.yaml`:

```yaml
enabled: true
once_per_day: true   # false: a new one at every sync
cutoff_hour: 18
sections:
  - id: weather
    kind: weather
    enabled: true
    place: Newcastle, Australia
    instruction: only mention rain if it's over 40%
  - id: calendar
    kind: calendar
    enabled: true
    calendars:
      - https://calendar.example.com/me.ics
  - id: news
    kind: news
    enabled: true
    url: https://www.abc.net.au/news/feed/51120/rss.xml
    mode: one-sentence
    max_items: 5
    skip: [sport]
  - id: new-on-card
    kind: new-on-card
    enabled: true
profile:
  about: I teach maths in Newcastle and ride to work.
  commute: bike
writer:
  kind: template
voice:
  engine: kokoro     # kokoro, piper, say, espeak-ng, azure or google
  id: af_heart       # the engine's voice (quaver briefing voices)
  rate: 1.0          # 0.5 to 2
  # region: australiaeast   # azure: the Speech resource's region
  # cloud_consent: true     # azure, google: agreed on this computer (in its profile)
```

#### Briefing sections from any address or program

Besides its own sources, the Daily Briefing can say values from any JSON
address, the newest items of any RSS or Atom feed, or whatever a program of
yours prints. The sections are kept in `briefing.yaml`, and:

```
quaver briefing add url URL ...          a JSON address or a feed
quaver briefing add command PROGRAM ...  a program on this computer
quaver briefing header ID NAME           set a url section's header value here
quaver briefing test ID                  fetch one section now, print its facts
```

A section that fails (no network, a wrong path, a script that exits with an
error) is left out of that briefing with a warning. The rest of the briefing
is made as usual. `test` shows the reason.

Both kinds of `add` take the flags the others do, with `--max` (the most items
to say) and `--timeout` (like `20s`, at most `5m`). In `add command` they go
before the program: everything after the program is its own. To change the
fields, headers or command of a section later, edit `briefing.yaml`.

**A JSON address.** Choose the values with `--field "LABEL=PATH"`, or
`--field PATH` to say the value alone. For example, a sports API that answers

```json
{"round": 9, "games": [{"home": {"name": "Sydney"}, "score": "3-1"},
                       {"home": {"name": "Perth"}, "score": "0-0"}]}
```

```
quaver briefing add url https://api.example.com/scores --id scores --title "Scores" \
    --field "Home=games[].home.name" --field "Score=games[].score"
quaver briefing test scores
```

says "Home: Sydney, Score: 3-1. Home: Perth, Score: 0-0."

| Path | Is |
|------|----|
| `current.temp` | a key inside another |
| `games[].score` | every element of a list: one item each |
| `games[0].score` | one element, counted from 0; `[-1]` is the last |
| `["odd.key"].x` | a key with dots, spaces or brackets in its name |

Fields in the same list are said together, one item per element. A field of an
outer list joins the items inside it: `leagues[].name` with
`leagues[].games[].score`. Fields that are in no list make one item. If
nothing is found, `test` says what the JSON has at its top.

**A feed.** Leave out `--field`. `--mode` and `--skip` work as they do for news.

**Headers and tokens.** `--header Authorization` asks for the header's value
(`Bearer ...`, all of it) and keeps it in the keychain, or where there's no
keyring, in the same private file as the server's password. It's never in
`briefing.yaml`. The value is only sent to the host it was given for: not to
another one the address redirects to, and if you change the section's `url` to
another host, set it again with `quaver briefing header ID NAME`. Do the same
on each computer. A key that's part of the address itself (`?key=...`) is in
`briefing.yaml` as you typed it, so prefer a header where the service has one.

Answers over 8 MB are refused, and the timeout is 15 seconds unless set.

**A program.** It's run directly, with its arguments exactly as given. For
pipes and variables, use `--shell` and one quoted line, run by `/bin/sh`. It
runs in your home folder, for at most 30 seconds unless set, and then it and
what it started are ended. It gets these variables:

| Variable | Is |
|----------|----|
| `QUAVER_BRIEFING_DATE` | the day the briefing is about, `2026-12-18` |
| `QUAVER_BRIEFING_TIMEZONE` | its time zone, `Australia/Sydney` |
| `QUAVER_BRIEFING_SECTION` | the section's id |

What it prints is said, one item per line (at most 20 unless set). For
example, a home server's status, in `~/bin/server-status`:

```sh
#!/bin/sh
df -h / | awk 'NR==2 {print "The disk is " $5 " full"}'
systemctl is-active --quiet jellyfin || echo "Jellyfin is down"
```

```
chmod +x ~/bin/server-status
quaver briefing add command --title "Home server" ~/bin/server-status
```

Or it can print one JSON object, for a title, times and exact values:

```json
{"title": "Home server",
 "items": [{"text": "The backup finished", "time": "02:10", "fields": {"size_gb": 41}}]}
```

Only `items` and each one's `text` are needed. `time` is `15:04` on the day
covered, or a full `2026-12-18T02:10:00+11:00`. `fields` are the values the
AI writer's script is checked against. Printing nothing is fine (there's
nothing to say); an exit code other than 0 leaves the section out, and the
last line of its error output is in the warning.

Program sections belong to this computer. They're on the player only in its
encrypted [profile](#profiles-each-computers-own-settings).

In `briefing.yaml`, the two kinds look like this:

```yaml
sections:
  - id: scores
    kind: url
    enabled: true
    title: Scores
    url: https://api.example.com/scores
    headers: [Authorization]        # names only; values are in the keychain
    fields:
      - {label: Home, path: "games[].home.name"}
      - {label: Score, path: "games[].score"}
    max_items: 5
    timeout: 20s
  - id: server
    kind: command
    enabled: true
    title: Home server
    command: [/home/me/bin/server-status, --short]
    # or, for /bin/sh:
    # shell: true
    # command: ["uptime | cut -d, -f1"]
```

#### The AI writer

The briefing's script is written by the template writer unless you choose
the AI writer. The AI writer reads the day's facts the same way, together
with your *About me*, and writes them up the way a person would brief you.
It links things up: rain at 3 pm and soccer at 4 pm become "take a jacket
to soccer". It follows each section's instruction and leaves out sections
with nothing worth saying.

**Setting it up (local, the default).** The AI runs on your computer with
[Ollama](https://ollama.com), so nothing leaves the computer.

```
quaver briefing writer setup
```

This checks for Ollama and, if it's missing, says how to install it:

- **macOS:** `brew install ollama` then `brew services start ollama`, or the
  app from ollama.com/download.
- **Linux:** `curl -fsSL https://ollama.com/install.sh | sh`. It runs as a
  service.
- **Windows:** the installer from ollama.com/download/windows.

Once Ollama is running, `setup` downloads the default model, `phi4-mini`
(about 2.5 GB, once only). It then writes a test briefing for a made-up day,
shows it with how long it took, and makes the AI writer the writer. `quaver briefing setup`
runs this step after the voice's. Options:
`--model NAME` for another Ollama model, and `--url` when Ollama isn't at
`http://localhost:11434`.

**Choosing the writer.**

| Command | Writer |
|---------|--------|
| `quaver briefing writer` | shows the writer in use |
| `quaver briefing writer template` | the plain template writer (no AI) |
| `quaver briefing writer local [--model M] [--url U]` | AI on this computer (Ollama): `phi4-mini` unless `--model`; `--model qwen2.5:7b` for better writing on a computer with 16 GB or more, at about twice the time |
| `quaver briefing writer cloud anthropic [--model M] [--key]` | Claude, through Anthropic's API: `claude-haiku-5-5` (cheap and fast) unless `--model`; `--model claude-sonnet-5-5` for better writing |
| `quaver briefing writer cloud openai-compatible --url BASE --model M [--key]` | any OpenAI-style API: OpenAI, OpenRouter, Groq, or LM Studio and llama.cpp on your network |

`quaver briefing preview --writer ai` writes today's briefing with the AI
writer and prints it, without changing the setting.

**Privacy.** The local writer sends nothing anywhere. A cloud writer is sent
each briefing's facts (your weather, calendar events, the news items and the
rest) and your About me, once per briefing. Choosing one says so and asks
first. Until you agree (`cloud_consent` in `briefing.yaml`), it isn't used.
In the terminal UI's Daily Briefing screen, a cloud writer shows the same
notice and a *Sending it* row: enter, then y, agrees; enter again withdraws.
Changing the provider or its address takes the agreement back, so each one
is agreed to on its own.
An OpenAI-style server at `localhost` isn't cloud and doesn't ask. API keys
are kept like the Navidrome password, in the keychain (or the `0600`
credentials file on a server without one), under `briefing@<url>`. They're
never in `briefing.yaml`. `--key` asks for a new one, without echoing it.

**Checks and fallbacks.** Every time, temperature, percentage, number and
name the AI writes is checked against the facts. "3 pm" matches 15:00, and
"25 degrees" matches 24.6 °C. Your About me counts as a source too, for
advice, so it can say "your ride in". If something doesn't match, the AI is
asked once more with the mistakes listed. A section it leaves out counts as a
mistake too. A section that is still wrong or missing
uses the template's words, and the log says what failed. If Ollama isn't
running, the model isn't installed, there's no key, or it takes longer than
the timeout, the whole briefing uses the template writer, with a one-line
note saying why.

**Settings** (`writer:` in `briefing.yaml`, set by the commands above):

```yaml
writer:
  kind: ai                 # template (default) | ai
  provider: local          # local | openai-compatible | anthropic
  model: phi4-mini
  url: http://localhost:11434
  timeout: 5m              # the whole briefing; 90s for cloud by default
  max_words: 450           # hard cap on the script's length
  max_articles: 3          # article summaries per briefing (8 for cloud)
```

Each news or Instapaper article in *summary* mode is summarised with its own
call, up to `max_articles` per briefing (each one takes a few seconds on a
CPU). Articles past the cap are read as their headline.

#### After the briefing

The briefing can go straight on to some music, a podcast episode or a
playlist when it ends. It does this only when the briefing plays to the end,
not when you skip or stop it.

| Command | After the briefing |
|---------|--------------------|
| `quaver briefing after` | shows the setting |
| `quaver briefing after none` | nothing (the default) |
| `quaver briefing after music [--length L] [--rules TEXT]` | music from the card |
| `quaver briefing after podcast` | the newest podcast episode you haven't finished (`--pick ai` lets the AI choose) |
| `quaver briefing after playlist NAME` | a playlist on the card |

`--length` is `one album` (the default), `2 albums`, `12 songs` or
`45 minutes`. With a length, a playlist is cut to it, and a podcast in
minutes gets as many episodes as fill it.

**Who picks.** With the AI writer set up (`quaver briefing writer`), its
model picks the music. It goes by your rules, your About me and the day: the
weekday, the weather and what's in your calendar. Rules are plain English,
for example "upbeat on weekdays; prefer albums I haven't played lately;
never Christmas music outside December". Without the AI, or if its answer
can't be used, simple rules pick instead:
- **Music:** the album you've played least lately, never-played ones first.
  Christmas music is only picked in December. With a length in songs, the
  songs are shuffled from those albums, leaving out any played this week.
- **Podcast:** the newest episode you haven't finished. The Daily Briefing
  itself is never picked.

`--pick rules` never asks the AI.

**Only what's on the card.** The pick is made at each sync, after the
briefing is written, and only from what's on the card then. That means the
songs Quaver synced (with the server's play history), the episodes, and the
playlists in `/Playlists`, without entries whose files are missing. It's
written to `/.quaver/briefing-next.m3u8` on the card, and the briefing's
show notes end with "Up next: …". With the briefing or the pick turned off,
the sync removes the file.

```yaml
after:
  mode: music              # none | music | podcast | playlist
  rules: upbeat on weekdays
  length: one album
  playlist: Morning        # for mode: playlist
  pick: ai                 # ai | rules
```

#### What Quaver has learned

Quaver learns what you like from three things only: the Daily Briefing, the
music it plays straight after it, and the first music you choose yourself
right after the briefing. Nothing else you listen to is used: not your other
music, podcasts or audiobooks, and not your play history. The player notes
what you skipped, what you heard to the end, and when you left the music it
picked for something else. At each sync the
companion learns from those notes, then empties them. What it learns is kept
on the card, in `/.quaver/preferences.json`, so every computer you sync with
uses the same.

To see it, open `quaver` → Daily Briefing → **What Quaver has learned**. Above
it, while the briefing is on, *Ask about clothing* turns the clothing question
on or off. The screen is in three groups:
- **News:** the feeds (by their names in your briefing), topics and
  headline words you listen to (liked) and skip (skipped), with why. For
  example, "skipped 9 of 10 crypto stories".
- **Clothing:** the temperatures the clothing advice uses: when you need a
  jacket, layers, when it counts as hot, sunscreen from which UV index, and
  what chance counts as rain. Each is what was learned from your answers to
  the player's question, or else the default.
- **After-the-briefing music:** the artists, albums and genres played after
  the briefing that you let play (liked) or skip (skipped). Leaving the music
  Quaver picked for something else counts like a skip: strongly in its first
  minute, a little after that. The first music you choose yourself right
  after the briefing counts as liked, once it plays 30 seconds or to its end.
  For example, "left 3 of 4 after-briefing picks by Big Thief" or "chosen
  after the briefing twice".

The screen shows the most liked and most skipped few of each group, and
everything you've set yourself. `quaver briefing learned` lists them all.
News lines are named the way their reasons are: "stories from ABC News",
"crypto stories", "stories with “budget” in the headline". In a narrow
terminal a long line is cut to fit; the line the cursor is on is then shown
whole under the list.

| Key | Does |
|-----|------|
| `l`, `n`, `d` | sets the line to liked, neutral or disliked |
| `enter`, `←`/`→` (Clothing) | types a temperature, or changes it by one |
| `c` | clears what you set: learning starts on that line afresh |
| `r` | resets the group the cursor is in |
| `R` | resets everything |

Anything you set is yours: learning never changes it. A disliked artist or
genre is never picked to play after the briefing.

Resetting forgets what was learned, and what you set yourself, so it asks
first: press `y` to reset, or any other key to keep it. Changes are saved to
the card straight away. With no card plugged in, the screen says so.

| Command | Does |
|---------|------|
| `quaver briefing learned` | lists everything learned, from the card plugged in |
| `quaver briefing learned reset news` | forgets the news group (also `clothing` or `music`) |
| `quaver briefing learned reset all --yes` | forgets everything |

Like the other card commands, these take `--device PATH` or `--card NAME`.

### Kids Mode

In Kids Mode the player plays only what you've allowed, never louder than the
volume limit, for no longer than the daily limit, and nothing at bedtime. A
child can't change its settings or leave Kids Mode without the PIN. You choose
what's allowed on the computer; the player gets it at each sync.

Set it up with the card plugged in:

```
quaver kids pin set                          # 4 digits, asked twice
quaver kids available                        # what's on the card
quaver kids allow album "Abbey Road"         # a name as on the card,
quaver kids allow playlist "Car songs"       # or part of it
quaver kids allow artist "The Wiggles"
quaver kids allow podcast "Story Time"
quaver kids allow sound "Brown noise"
quaver kids allow sounds                     # every sound, also those added later
quaver kids allow mix "Rainy Cabin"          # a Sound Mix saved on the player
quaver kids allow mixes                      # every mix, also those saved later
quaver kids volume -20                       # dB, -74 to 0; off for no limit
quaver kids daily 1h30m                      # a day; off for no limit
quaver kids bedtime 19:30 06:30              # off for none
quaver sync
```

`quaver kids list` shows what's allowed, and `quaver kids remove album "Abbey
Road"` takes it out (`quaver kids remove sounds` for all sounds, `quaver kids remove mixes` for all mixes). Mixes are
made on the player, so `available` lists those saved there (the card's `/.quaver/mixes.cfg`); one allowed by a name
that isn't saved plays once a mix with that name is. `quaver kids status` shows the settings and, with the card
plugged in, whether Kids Mode is on and how long it played today.

**In the terminal UI**, press `m` on Home, or choose *Kids Mode*. Each change
is saved as you make it, and the player gets it at the next sync.

- **Allowed music:** *Playlists*, *Albums* and *Artists* each open a list: what's
  on the card, then the rest of your library, marked *(not on the card)*.
  Allowing something doesn't put it on the card: the card's own settings still
  decide what's synced.
  - space or enter ticks an item. `/` filters the list by name (or by artist,
    for albums), `t` shows only what's ticked, and `r` reads the list again.
  - Something you allowed stays in the list when it's no longer on the card or
    in your library, so you can untick it.
- **Allowed podcasts:** *Shows* lists the shows on the card and the ones you
  subscribe to.
- **Allowed sounds:** *Sounds* lists the sounds on the card and those this
  computer could put there (see "Sounds"). *All sounds* also allows the ones
  added later; untick one sound, and the others stay allowed one by one.
- **Allowed mixes:** *Mixes* lists the Sound Mixes saved on the card: they're made on the player, so plug it
  in to see them. *All mixes* also allows those saved later; untick one mix, and the others stay allowed one by one.
- **PIN:** *Set PIN* (or *Change PIN*) asks for it twice, and doesn't show it.
  Without a PIN, Kids Mode can't be turned on.
- **Limits:** space turns each one on or off, ←/→ change it, and enter lets you
  type it.
  - *Loudest volume* is how far up the player's volume goes, as a percentage of
    its range and in dB.
  - *Listening a day* moves by a quarter of an hour; you can type any number of
    minutes (`50`, `1h30m`).
  - *Bedtime* is when nothing plays (`19:30 06:30`). Its *from* and *to* also
    have rows of their own.
- **On the player:** for each card plugged in, whether Kids Mode is on, and how
  long it was used today. Press `r` to read it again.

Albums are found by their album artist and title, artists by name (a song's
artist or album artist), podcasts by show and playlists by name. You can allow
something that isn't on the card yet, or with no card plugged in: give an album
as `"ARTIST/ALBUM"` (`quaver kids allow album "The Wiggles/Hot Potato"`). The
player gets it once a sync puts it on the card.

- **Forgotten the PIN?** Run `quaver kids pin set` and sync. The player takes
  the new PIN at that sync; until then the old one still works on the player.
- **Changes on the player.** Out of Kids Mode, "Add to Kids Mode" on the player
  allows something (or takes it out) there and then. The next sync brings those
  changes to the computer. If you changed the same thing on a computer since
  the player's last sync, the computer's change wins. The player's clock
  doesn't matter.
- **Something no longer on the card** (an album not synced any more) is left
  out of what the player gets, but stays allowed. It's allowed again when a
  sync puts it back on the card.
- **Several computers.** Kids Mode's settings travel with the card's other
  settings (see "Several computers"). What's allowed on two computers, or on
  the player, all stays.
- **The player keeps up to 1,000 allowed items.** Past that, the rest are left
  out (the log says so).
- **The PIN** is never stored: only a salted hash of it is, here and on the
  card. A PIN keeps a child out, not an adult with the card and a computer: a
  four-digit PIN can be found from the hash.

### Sounds

Sounds for sleeping or concentrating, which loop on the player without a gap:
brown, pink and white noise and a fan, which Quaver makes itself (nothing is
downloaded), recordings from nature, and your own files.

It's off until you turn it on, for each card:

```
quaver sounds on              # the four noises, and everything in your folder
quaver sounds list            # the sounds, their sizes, what's on the card
quaver sounds remove white    # take one off
quaver sounds add fan         # choose one (this also turns Sounds on)
quaver sounds add rain        # one of the nature sounds
quaver sounds preview brown   # play 10 seconds on this computer
quaver sounds off             # take them all off the card
```

The next sync makes the change on the card. The four noises take about 41 MB.
They're made the first time they're needed, which takes a few seconds, and kept
on the computer.

In the terminal UI it's the Sounds screen (`n` on Home): space chooses a sound,
`p` plays 10 seconds of it, and the total is at the bottom. Changes are saved as
you make them. For a card that isn't plugged in, they're saved on the computer
for its next sync.

**Nature sounds.** Light rain, rain on a roof, distant thunder, ocean
waves, a stream, a crackling fire, night crickets and morning birdsong. They take
about 35 to 80 MB each, and about 520 MB for all eight. They're real recordings from
[Freesound](https://freesound.org), free to use (CC0 or CC BY), made to loop
without a gap. None is chosen until you choose it: `quaver sounds add rain`, or
space in the Sounds screen. Each is downloaded the first time a sync or a preview
needs it, then kept on the computer. If the download fails, the sync
says so, does the rest, and tries again next time. The recordists are in
*Sounds → About* on the player.

**Your own sounds.** Give Quaver a folder on your computer:

```
quaver sounds folder ~/Music/Sleep
quaver sounds folder off
```

- Its audio files (not those in folders inside it) are copied to the card as
  they are, and marked "Yours" in the lists. Files you add to the folder later
  come too, unless you've taken one of yours off: then you choose each one.
- **FLAC and WAV loop without a gap**, if the file itself does: its end has to
  lead into its start. MP3, OGG and M4A may tick faintly each time they repeat.
  Opus clicks each time, so convert it to FLAC. The lists say so.
- A file deleted from the folder is taken off the card at the next sync. If the
  folder can't be read (a disk that isn't plugged in), its sounds stay.
- With several computers, the choice of sounds travels on the card, but each
  computer has its own folder. Sounds from another computer's folder stay on the
  card until you take them off.

The sounds go in `/Sounds` on the card, with `credits.txt`, which says who made
each. They aren't in your music library, and playing them isn't scrobbled. Quaver names its
files with a number first ("01 Brown noise.flac", "50 My rain.mp3"). Other files
you put there yourself are left alone.

### Background sync

`brew services start quaver-beta` (or `quaver`) runs `quaver agent`. It watches for the card and
syncs once each time it's plugged in (if `auto_sync` is on), then notifies you
and ejects the card if you asked it to. Turn it off with
`brew services stop quaver-beta` (or `quaver`).

`quaver eject [--device PATH | --card NAME]` ejects a card by hand, as a sync does: the player says *Safe to
unplug*. Not while a sync is running on it. On Linux, `--power-off` also powers the drive off (as a desktop's
"Safely remove" does): the player then leaves its USB screen as if unplugged.

#### One program runs the syncs

While the agent runs, it runs every sync on this computer. The terminal UI and
`quaver sync` ask the agent to sync and show its plan and progress; they don't
sync themselves. Pressing enter at the plan (or answering `y` in `quaver sync`)
tells the agent to go ahead. Without the agent, the terminal UI or `quaver sync`
runs the sync itself, and the other windows and commands reach that one instead.
So a second `quaver` window, `quaver install` and `quaver sync pause` always
find the sync, wherever it runs. They talk to it through `control.sock` in the
config folder (only your user can use it).

If the agent runs a different version from the `quaver` you start (after a
`brew upgrade`), `quaver` asks it to restart, and brew services starts the new
version (*restarting it…*). If no new agent starts, `quaver` says so, runs the
sync itself, and tells you to run `brew services restart quaver-beta`
(`quaver` with the stable formula).

To watch a sync, run `quaver` and open the card. You see the same screen,
whichever program runs it:

- **The plan:** what will be added, replaced and removed, the download size and the free
  space after it, why songs are fetched, and where they come from (library, playlists,
  favourites, fill). Under the plan are the first few paths of each section.
- **Progress:** the bar, the phase with its count and bytes, the current file, and the
  last few items handled. Failures are marked ✗.
- **The result:** what was added, replaced and removed, and any failures.

A sync that is waiting, for example while a firmware update is installed, shows
"Paused for firmware update" in place of the progress bar, here and in `quaver sync`.
It carries on where it was.

#### Pause, resume and stop

From any terminal on the same computer:

```sh
quaver sync pause      # pauses within a second or two
quaver sync resume     # carries on where it was
quaver sync stop       # ends it; progress is saved, and the next sync carries on from there
```

In the terminal UI's Sync screen, press `p` to pause or resume and `x` to stop.
Add `--device PATH` or `--card NAME` if more than one card is plugged in. They work on any
sync on the card: the background agent's, the terminal UI's, or another
`quaver sync`. A pause takes effect at once, even in the middle of a big
download or a server transcode: the files in progress are dropped (their
partial files deleted) and fetched again after the resume. Everything already
finished is kept and recorded in `.quaver/state.json`.

A sync you paused stays paused, even across a firmware install, until you
resume it. `quaver sync stop --force` ends a sync that doesn't answer (an
older version, or a stuck process), the same way as `quaver install
--force-stop-sync`.

Leaving the screen doesn't stop the sync. When you open a sync that another
program started, the key line at the bottom shows who runs it (the agent, or
another `quaver` window), and when it finishes you can press `r` to sync again.

`quaver sync` while a sync runs on the card follows it: its plan, then its progress line
by line, the same as for its own sync, until it finishes. Ctrl-C stops watching, not the
sync. Ctrl-C in a `quaver sync` that runs the sync itself (no agent) stops it cleanly.

A sync holding the card that doesn't report its progress (an older quaver, or another
computer) is shown with its pid, computer and start time. Quaver waits for it to finish,
then offers to sync. Every sync writes its stage, plan, progress and recent items to
`sync-<device id>.json` in the log folder: at most twice a second, and under 32 KB
however big the plan. It isn't written to the card.

### Firmware updates

To update the firmware on the H2, plug the card in and run
`quaver install /Volumes/<card>` (on Linux, the card's mount point), or open
the **Updates** screen. Both show the channel, the firmware installed on the
card (`.rockbox/quaver.version`) and the newest firmware available, then
install it. `quaver install` also prints the companion binary it ran from, where
the channel and update feed came from, and the release it chose. If the card
already has that release or a newer one, it says there is nothing to do; add
`--force` to reinstall anyway. The channel decides what "newest" means: `quaver-beta` installs
the newest release including betas (so 0.2.0-beta.10 after 0.2.0-beta.9),
and `quaver` installs stable releases only. `quaver version` shows the
channel. Installing checks
the download against `SHA256SUMS` and only overwrites the files in the
release, so your settings, database and bookmarks are kept. A library sync
never changes the firmware unless you turn on
[automatic updates](#automatic-firmware-updates). Restart the player after installing: until then
it runs the old firmware and keeps the theme it loaded at start-up.

**Progress.** An install shows one bar from 0 to 100 % over all its steps, with the step it's on:
*Downloading 7 of 18 MB* (not when you give `--zip`), *Checking the download* (the `SHA256SUMS` check),
*Extracting*, *Copying 412 of 980 files* and *Verifying 412 of 980 files*: each file copied to the card is
read back and checked against the release, and `quaver.version` is only written once they all match, so a
copy that went wrong is installed again next time. The bar is the work done: the bytes of each step, weighted
by how slow they are (writing to the card counts most; a small file costs about as much as its bytes do),
so it doesn't jump or stand still. It never goes back, and it reaches 100 % only when the install is done.

Wherever it shows, an install is headed **Updating firmware**:

- `quaver install` shows it on one line, as `quaver sync` does:
  `Updating firmware [██████████░░░░░░░░░░░░░░]  42%  Copying 412 of 980 files`.
- The **Updates** screen says *Updating firmware to* the release, with a bar like the sync screen's, the
  percent and the step.
- The **automatic update** before a sync shows the same bar under *Updating firmware*: the sync screen's
  title, its first line, and `quaver sync`'s line (`quaver status` says *updating firmware* too). Once the
  install is done and the sync proper starts, they say *Syncing* again. The check for an update, before it,
  is part of the sync: *Syncing: checking for new firmware*.
- The player's **USB screen** shows *Updating firmware* with the step and the bar, in your theme, then
  *Firmware installed* and *Reboot when asked*, or *Update failed* and why. The automatic update goes back to
  *Syncing* when the sync starts. The firmware running during an update is the one being replaced: if it's
  older than the USB screen's *Updating firmware*, it heads the install *Syncing*, with *Updating firmware:*
  and the step under it. While a sync is running on the card, an install from **Updates** or `quaver install`
  shows the sync until it pauses for the install, then the install, and the sync again when it carries on.

You can install firmware while a sync is running on the card (for example
the background agent's). The firmware is downloaded and checked first. The
installer then asks the sync to pause and shows *Pausing the sync…*. The sync
pauses within a second or two, whatever it's doing: uploading play history,
planning, downloading (even a large file or a slow transcode), fetching art
or lyrics, or waiting for you to confirm its plan. Downloads in progress are
dropped, their partial files deleted, and `.quaver/state.json` saved. Its progress shows
*Paused for firmware update*. The firmware is installed, and the sync then
carries on where it stopped, fetching the dropped files again. Firmware only goes into `.rockbox/`, and the sync
only writes `.quaver/`, `Music/` and `Playlists/`, so neither touches the
other's files.

- The pause request is `pause-<device id>.json` in the log folder. It's
  removed when the install ends, whether it worked, failed, or you pressed
  Ctrl-C.
- If the installer crashes, the sync ignores its request once that process
  is gone, or after 10 minutes.
- If the sync doesn't pause within 60 seconds, nothing is installed. Only a
  sync from an older companion (one that pauses only between
  files), or a stuck one, takes that long. The message names its pid and
  version and tells you to run `quaver install PATH --force-stop-sync`.
- `--force-stop-sync` first asks the sync to pause as usual. If it doesn't
  within 5 seconds, it stops it: a stop request, then SIGTERM (the sync saves
  its progress), then SIGKILL if it still hasn't exited. A lock left by a
  process that's gone is removed. Then it installs. The next sync carries on
  from what was saved.
- A sync on another computer is never stopped: the message names that
  computer. Let it finish there. If that computer isn't syncing any more,
  delete `.quaver/sync.lock` on the card.
- Before pausing anything, `quaver install` restarts a background agent of
  another version (see [Install](#install)).
- A sync set to eject the card when done never ejects during an install. If
  it is already ejecting, the install stops and asks you to plug the card in
  again.

Update the companion itself with `brew upgrade quaver-beta` (or
`brew upgrade quaver`).

#### New companion versions

When a newer quaver is available, the companion says so, with the command
to run:

```
quaver 0.2.1 is available: brew upgrade quaver
```

- **Where it appears:**
  - at the end of a CLI command (on stderr, and only in a terminal, not
    when the output goes to a pipe or a log);
  - in `quaver version`;
  - under *Updates* on the terminal UI's Home screen.
- **Which release it looks for:** the same update feed as the firmware,
  for the companion's own channel: the `quaver-beta` formula counts betas,
  `quaver` counts stable releases only. The `brew upgrade` command names
  the formula you installed. Versions are compared like the firmware's
  (0.2.0-beta.10 is newer than 0.2.0-beta.9, and 0.2.0 is newer than any
  0.2.0 beta).
- **It never slows a command down:** commands only read the last answer,
  kept in `update-check.json` in the config folder. When that answer is
  more than a day old, a separate background `quaver update-check` asks
  the feed (5-second timeout) for the next command.
  - Offline, nothing is shown, and the feed isn't asked again for an hour.
  - `quaver update-check` asks at once.
- **The background agent** never prints it. It sends one notification per
  new version (if `notify` is on), and restarts itself after you upgrade
  (see [Install](#install)).
- **Turning it off:** `quaver config set update_check off`, or set
  `QUAVER_NO_UPDATE_CHECK=1` in the environment. A `dev` build never checks.

#### Automatic firmware updates

Off by default. Turn it on with `quaver config set auto_update_firmware on`,
or press **a** on the **Updates** screen (press it again to turn it off). It
is saved in `config.yaml` as `auto_update_firmware: true`, and the
background agent picks the change up at its next sync, with no restart.

When it's on, each sync (the agent's when you plug the card in, `quaver sync`,
or a sync from the terminal UI) first checks for newer firmware, exactly as
`quaver install` does without `--force`:

- It uses the same channel and update feed.
- It checks the download against `SHA256SUMS`.
- It compares with the card's `.rockbox/quaver.version`, and never reinstalls
  the same release or installs an older one. A card without a
  `quaver.version` is left alone, and the notification says so: put Quaver
  on it with `quaver install`.

If there is newer firmware, the sync installs it, logs it, and then carries on.
While it installs, the player's USB screen, the sync screen and `quaver sync` say *Updating firmware*, then
*Syncing* once the sync starts. The
notification, `quaver sync` and `quaver sync status` then say *Updated
firmware X → Y* (the terminal UI says *Firmware updated to Y*). The player
doesn't restart by itself: when you unplug it, it asks *Boot file changed.
Reboot now?*. Choose Yes to start the new firmware.

The update feed is asked at every sync, so a beta published minutes ago is
installed the next time you plug in (it's one request per plug-in). After a
failed check, such as when this computer is offline, the feed isn't asked again for 5
minutes, so plugging in again and again doesn't keep retrying. Those syncs
say *Firmware not updated:* and why, as does a card whose version is unknown.
`quaver sync status` shows whether automatic updates are on, the last check
(the newest release found, or why it failed and when it's asked again), and
the last sync's firmware outcome. The last check is kept in
`firmware-check.json` in the config folder.

A failed check or install never stops the sync. The sync goes ahead on the
current firmware and ends *with a warning* that gives the
[cause](#when-a-sync-fails):

- **Connection**: this computer is offline.
- **Server**: the feed refused (for example, GitHub's rate limit), or the
  download didn't match its checksum. Nothing was installed.
- **Card**: the card is full or read-only.

If an install stopped part-way, `quaver.version` still names the old firmware,
because it's written last. Finish the install with `quaver install
/Volumes/<card>`, or wait for the next automatic update. A dry run
(`quaver sync --dry-run`) never installs.

### Settings from your Mac

The companion can change the player's own settings: Theme, Mode, Volume, Shuffle and the rest. It can also save
them to a file and load them onto another player.

**How a change reaches the player.**
- **Queued:** the companion never edits the player's `config.cfg`. It queues the change in
  `.quaver/pending-settings.cfg` on the card.
- **Applied:** the player applies queued changes **when you unplug it, or on its next start**, then deletes the file.
- **Pending until then:** a queued change shows as *pending*.
- **Result:** the player writes what it applied and anything it refused to `.quaver/settings-applied.json`. The
  companion shows that the next time you plug the player in.
- **Firmware support:** this needs Quaver firmware that reads the queued file. Older firmware ignores it, and
  changes stay *pending*.

**In the terminal UI.** On Home, select the player and press `p` for *Player settings*. It has the same sections
and words as the player's own *Settings*:
- **Appearance:** Light / Dark (Light, Dark or Scheduled; *Light from* and *Dark from* show when it's Scheduled), Colours (Original, Red, Amber, Green, Violet
  or Pink), Theme.
- **Behaviour:** Resume on Power On, then the player's groups (B1-T90):
  - **Behaviour › Pomodoro:** End, Maximum, Keep screen on.
  - **Behaviour › Screen:** Brightness, Timeout.
  - **Behaviour › Power & battery:** Auto Power Off, Power Button (Lock Buttons, Turn Off Screen or Screen Off and
    Lock), Power Button Double-Press (Bluetooth Settings, Turn Bluetooth On/Off, Play/Pause, Sleep Timer, Pomodoro,
    Sounds, Home or Nothing), Battery Care.
  - **Behaviour › Lists & scrolling:** Scrolling (Natural or Standard; *Standard (default)* until you pick one, see
    [Controls](#controls)), List Wraparound (Off or On), Jump Letter.

  A message names a grouped setting with its group: *Pomodoro › Maximum: 1h*.
- **Sound:** Volume Limit, EQ Preset (Flat, Bass, Treble or Vocal; *Custom* is only set on the player, by tuning the
  equalizer, and shows here as Custom), Balance, ReplayGain, Crossfade.
- **Bluetooth:** Bluetooth (Off or On; `quaver settings set bluetooth on`). Only the switch: pairing is on the player,
  and what's paired stays there. Firmware without Bluetooth (stable releases, for now) ignores it.
- **Advanced:** every other Rockbox setting, from a terminal (below).

The player's Sleep timer and Date & time aren't here: they aren't saved settings (the sleep timer is off again after
a restart, and the clock is set on the player).

Keys:
- `←`/`→` change a setting (only valid choices are offered).
- `w` or `ctrl+s` queues your changes for the player.
- `x` drops the queued change on that row.
- `s` saves a copy of the player's settings on this computer; `o` queues that copy back.

A player that isn't plugged in has *Player settings* too: changes are saved on this computer and written to it at
its next sync (see [Cards on this computer](#cards-on-this-computer)).

**In a terminal:**

```
quaver settings                          list everything (pending changes are marked)
quaver settings get theme
quaver settings set theme orbit
quaver settings set light-dark scheduled
quaver settings set light-from 07:30     (times on the half hour)
quaver settings set volume-limit -20
quaver settings set "start in screen" wps   (any Rockbox setting, by its config.cfg name)
quaver settings discard [theme]          drop queued changes
quaver settings export ~/h2.cfg          save the settings to a file
quaver settings import ~/h2.cfg          queue them (on this or another player)
quaver settings save-profile             keep a copy on this computer, for this player
quaver settings restore-profile          queue that copy back (after re-formatting the card, say)
```

Plain names:
- Appearance: `light-dark`, `light-from`, `dark-from`, `colours`, `theme`.
- Behaviour: `resume`, `brightness`, `screen-timeout`, `auto-power-off`, `scrolling`, `wraparound`, `jump-letter`, `power-button`.
- Sound: `volume-limit`, `eq-preset`, `balance`, `replaygain`, `crossfade`.

Anything else uses the Rockbox name from `config.cfg`, in quotes when it has spaces. Values are checked before
anything is written: a Quaver setting must be one of its choices, and a Rockbox setting must be one the player has,
with a valid value. `import` takes an export or any Rockbox `.cfg`, such as a theme. It skips, and lists, names the
player doesn't have and values it can't use. Add `--device PATH` or `--card NAME` when more than one player is plugged in.

**When the player isn't plugged in**, use `--card NAME`: `quaver settings --card Kitchen set theme orbit` saves the
change on this computer (*saved on this computer: written to Kitchen at its next sync*), and `list` and `get` show
this computer's copy, with that change pending. `discard`, `import` and `restore-profile` work the same way;
`discard` only drops changes saved on this computer (a card's own `pending-settings.cfg` waits for the card). See
[Cards on this computer](#cards-on-this-computer).

### Several computers

The companion's settings travel on the card. Subscribe to a podcast or change
the briefing on one computer, plug the card into another, and it has the change
before that sync starts. There's nothing to set up. Each setting is merged on its
own, and the newer change wins: edits to different things on two computers
both stay.

| Travels | Stays on each computer (in italics: travels [encrypted](#passwords-and-private-links) if you set a passphrase) |
| --- | --- |
| podcast subscriptions and pre-download | *passwords and API keys* |
| the briefing: sections, About me, writer and voice choices, after | *calendar (ICS) links, the Instapaper feed, API keys and header values in the briefing* |
| servers: name, URL and username | *what differs between computers, in each one's [profile](#profiles-each-computers-own-settings): folders, the briefing's schedule and programs, `auto_sync`, `notify`, `update_feed`* |
| `channel`, `auto_update_firmware`, `update_check` | which profile it uses |
| Kids Mode: what's allowed, the limits, the PIN's hash | `sync_settings_to_card`, `sync_about_to_card` |

On a new computer, run `quaver` and plug in the card. Without a passphrase, it
asks for what doesn't travel: the password of each server (**Servers**, `e`) and the link of each
calendar. A podcast feed with a password or a token in its address
(`https://you:password@…`, `…?auth=…`) also stays: subscribe to it on each
computer, or set a passphrase.

- **Removing travels too.** Unsubscribe from a podcast or remove a briefing
  section on one computer, and it goes from the others when they next see the
  card. A removal is remembered for 90 days.
- **Except servers.** Signing out of a server affects only that computer. The
  others keep it, and the card doesn't bring it back until you add it again
  there. If you change a server's URL or username, the other computers get the
  new one and keep the old one until you remove it there.
- **Clocks.** "Newer" goes by the computers' clocks. Changing something you can
  see always counts as newer, even on a computer whose clock is behind.
- **Older companions** ignore the settings on the card. What you change with
  one, or by editing the files, travels once a companion that knows about this
  runs on that computer; it counts from when the file was last saved.

**Who can read it.** Anyone holding the card can read
`.quaver/settings.json`, which never has passwords or private links in it:
your servers' addresses and usernames, your podcasts,
and About me. The terminal UI says so once. To keep some or all of it off:

```
quaver settings push --no-about                 # About me stays here, from now on
quaver config set sync_about_to_card off        # the same, at the next sync
quaver config set sync_settings_to_card off     # nothing travels to or from here
```

`--no-about` takes this computer's About me off the card, its backup copy
included. A computer that already has it keeps it, and puts it back on the card:
turn it off on each. Turning `sync_settings_to_card`
off leaves what's on the card; delete `.quaver/settings.json` and
`.quaver/settings.json.bak` to remove it.

**Looking and overriding.** `quaver settings status` lists what differs between
the card and this computer, which side is newer, and what the last merge did.
`quaver settings pull` takes the card's settings even where this computer's are
newer, and `quaver settings push` puts this computer's on the card even where
the card's are newer. Both replace everything that travels, including removing what
the other side doesn't have (except servers), and other computers follow.

What a card syncs (libraries, playlists, which shows) is in the card's own
`device.yaml` and has always gone with it.

### Passwords and private links

Server passwords, API keys, calendar and Instapaper links, and podcast feeds
with a login in them stay on each computer, until you choose a passphrase to
encrypt them with. Then they travel on the card too, in a vault: one file that
nobody can read without the passphrase.

```
quaver vault create       # on the computer that has them, with the card plugged in
quaver vault unlock       # on each other computer, once
```

Type the passphrase twice when you create it, or press Enter to have one made
of six random words. It has to be at least 12 characters: whoever has the card
can try as many as they like. Quaver doesn't keep it, so write it down or use a
password manager. After `unlock`, that computer remembers the vault, and
passwords arrive and leave with every sync. The newest change to each one wins.

- **Forgot it?** `quaver vault reset` makes a new vault with a new passphrase
  and what this computer has. Your computers keep their own passwords.
- **Changing it:** `quaver vault change-passphrase`. Your other computers go on
  working with what they have, but share nothing more until each is given the
  new one. If someone else knew the old passphrase, change the passwords too.
- **Signing out** of a server on one computer leaves the others signed in.
  Other removals, such as an API key or a calendar link, travel.
- **Removing a server from all your computers:** `quaver vault remove-server NAME`
  asks first, then takes the server and its password off the card and this
  computer. Your other computers drop both when they next see the card, if they
  have the vault unlocked and a companion that knows about this. It needs the
  vault: without one, or if it's locked here, remove the server on each
  computer instead. Add the server again on any of them and it comes back.
- **A second card** gets the same vault at its next sync. If it already has another
  one, quaver asks you to unlock it, and then merges the two.
- **Damaged:** `quaver vault repair`, on a computer that had it open.
- `quaver vault` shows the state and what's in the vault, never the values.
- **Not on the card:** without a vault, or while it's locked, a podcast feed,
  server, news feed or web address with a login in it stays on this computer.
  `quaver vault status` names each one and says why, and so does the sync, once.

In the terminal UI it's all in **Sync to player** (`v` on Home): what's on the
player and what isn't, and why; creating, entering, changing and resetting the
passphrase; and profiles. When a player whose passphrase this computer doesn't
have is plugged in, Home says so on one line: `v` to enter it, `x` not now. It
doesn't ask again until quaver is opened again. Servers has `x` to remove a
server everywhere, next to `d`, which signs out on this computer only. Everything
but entering a player's passphrase works with the player unplugged too: the
change goes across the next time it's plugged in.

A sync never stops to ask for the passphrase. If the vault is locked, the rest
syncs and quaver tells you once. On a server without a terminal, give the
passphrase on standard input, or name a file that has it:

```
QUAVER_VAULT_PASSPHRASE_FILE=/run/secrets/quaver-vault quaver vault unlock
```

An AI writer's key is for one address, which is in each computer's
[profile](#profiles-each-computers-own-settings): the key arrives, and is used once
the same address is set there.

To stop using the vault, delete `.quaver/vault.json` and `vault.json.bak` from
the card, and `~/.config/quaver/vault.json` from each computer. Otherwise the
next sync puts it back.

If you also use an older companion and chose shows by name for a card, it no
longer recognises a podcast whose address has a login in it, and takes its
episodes off the card. Upgrade it to put them back.

### Profiles: each computer's own settings

Some settings only make sense on one computer. A laptop and a server differ in
whether they sync by themselves, where your folders are and what the briefing
runs. Each computer keeps these in a **profile**, saved on the player and
encrypted. Another computer can enable it, and a wiped one can have it back.

A profile has:
- `auto_sync`, `auto_mount`, `notify` and `watch_paths`
- the folder of your own sounds (`sounds.extra_dir`)
- the briefing's schedule
- briefing sections that run a program, and their place among the others
- the address of the briefing's AI writer, such as the local Ollama
- agreeing to send the briefing to a cloud writer or voice
- `update_feed`, where firmware and companion updates come from

Profiles are in the same encrypted vault as your passwords, so they need a
passphrase: `quaver vault create` on the first computer, `quaver vault unlock` on
the others (see [Passwords and private links](#passwords-and-private-links)).
Without one, or while the vault is locked, each computer goes on working with its
own settings. They just aren't on the player.

Once it's open, each computer gets a profile with its own name and the settings it
has, and nothing about how it works changes. A profile from another computer is
never used until you enable it.

```
quaver profile                        the profiles, and which computers use them
quaver profile show Server            what's in one, and what it would change here
quaver profile enable Server          use it here: shows the changes, then asks
quaver profile new Laptop             a new one for this computer, with its settings now
quaver profile copy Server Spare      copy one; the copy isn't enabled
quaver profile rename Spare Attic
quaver profile delete Attic
```

Two computers with the same name get two profiles. Then use the start of the
id, which the list shows.

- **Before you enable one**, read what it shows. Where updates would come from is
  first, then the programs it would run, where the briefing would be sent, its
  schedule and its folders. `--yes` skips the question, not the list.
- **Your earlier settings** stay in the profile you had. Enable that to go back.
- **Two computers can share a profile.** A change on one reaches the other at its
  next sync, and the newer change of each setting wins. To stop sharing, run
  `quaver profile new NAME` on one of them.
- **Three things always need your OK on each computer**, even in a shared
  profile: a new `update_feed`, sending the briefing to another cloud provider or
  address, and a program the briefing would run. That's a new program, a changed
  one or one that was turned on. Until you agree, the computer goes on as it was:
  it keeps its update address and the program it had, and sends nothing to the new
  provider. Retitling, moving, turning off or removing a program section applies
  at once. `quaver profile` says what's waiting, and `quaver profile enable` with
  the name of the profile you already use shows it and asks.
- **A shared briefing schedule** makes every computer that uses the profile write
  the briefing. The first one that day goes on the player.
- **A folder or program this computer doesn't have** is kept in the settings. You
  see a note, and syncing goes on.
- **Deleting a profile another computer uses** takes nothing from it: it keeps its
  settings in a new profile of its own.

**A new or wiped computer.** Plug in the player, run `quaver vault unlock`, then
enable the profile the computer had. About me doesn't come back if
`sync_about_to_card` was off: it was only on that computer. The profile it made
before you enabled the old one can go: `quaver profile delete`.

With `sync_settings_to_card` off, profiles aren't on the player either.

In the terminal UI: `v` on Home, then *Profiles*. `enter` on a profile shows
what's in it and what enabling it would change here, and `y` enables it. On the
profile you use, it shows what waits for your OK, and `y` agrees. `n`, `c`, `r`
and `d` make, copy, rename and delete one.

### Set up a second computer

Say the Mac has everything, and you're adding a Linux laptop.

1. **On the Mac**, with the player plugged in: open `quaver`, press `v` (Sync to
   player), choose *Create a passphrase*, and type one twice, or press `ctrl+g`
   to have one made. Write it down. Your passwords and private links go on the
   player, encrypted.
2. **Install quaver on the laptop** and plug the player in there. Open `quaver`:
   your servers, podcasts and briefing arrive by themselves. Home says the
   player has passwords on it: press `v` and type the passphrase. That's the
   only time this laptop asks for it.
3. The laptop now has the servers' passwords and the private links. It has a
   profile of its own, with its own settings. To use the Mac's settings instead
   (say it's replacing the Mac): Sync to player, *Profiles*, the Mac's profile,
   read what it changes, then `y`.
4. From now on, a change on either reaches the other through the player.

The command line does the same: `quaver vault unlock` and `quaver profile`.

### Card format

Rockbox needs the card formatted as FAT32. If the card is exFAT or NTFS, the
companion warns you and shows the command to reformat it. It never formats
anything itself.

### Files

| What | Where |
| --- | --- |
| Computer settings | `~/.config/quaver/config.yaml` |
| Passwords and API keys | OS keychain, service `quaver` (when each was changed: `~/.config/quaver/secret-times.json`) |
| Passwords and private links shared between your computers, encrypted | `.quaver/vault.json` on the card (the copy before the last save: `vault.json.bak`) |
| This computer's copy of them, encrypted | `~/.config/quaver/vault.json` |
| Card settings | `.quaver/device.yaml` on the card (the copy before the last save: `device.yaml.bak`) |
| Settings shared between your computers | `.quaver/settings.json` on the card (the copy before the last save: `settings.json.bak`) |
| This computer's copy of them, with when each changed | `~/.config/quaver/settings-sync.json` |
| Which profile this computer uses | `~/.config/quaver/profile.json` |
| Sync state | `.quaver/state.json` on the card (the copy before the last save: `state.json.bak`) |
| Player settings waiting to be applied | `.quaver/pending-settings.cfg` on the card |
| What the player did with them | `.quaver/settings-applied.json` on the card |
| Saved copies of player settings | `~/.config/quaver/profiles/<device id>.cfg` |
| Sleep and focus sounds made by Quaver | `~/Library/Caches/quaver/sounds` (macOS), `~/.cache/quaver/sounds` (Linux) |
| Cards this computer has seen, and settings saved for their next sync | `~/.config/quaver/cards.yaml` |
| Daily Briefing: sections, "About me", writer and voice | `~/.config/quaver/briefing.yaml` |
| Kids Mode: what's allowed, the limits and the PIN's hash | `~/.config/quaver/kids.yaml` |
| Kids Mode for the player | `.quaver/kids.cfg` on the card, written at each sync |
| Kids Mode changes made on the player, until the next sync | `.quaver/kids-edits.txt` on the card |
| When each version of `kids.cfg` was written | `.quaver/kids-generations.txt` on the card |
| The player's Kids Mode: on or off, played today | `.quaver/kids.state` on the card |
| Daily Briefing: the speech engine and voices (`quaver briefing voice setup`) | `~/.local/share/quaver/tts/` (or `$XDG_DATA_HOME/quaver/tts/`) |
| Logs (macOS) | `~/Library/Logs/quaver/` |
| Logs (Linux) | `~/.local/state/quaver/` (or `$XDG_STATE_HOME/quaver/`) |
| Progress of the running sync | `sync-<device id>.json` in the log folder |
| Progress for the player's USB screen | `.quaver/usb-status.bin` on the card. The firmware makes it; the companion only updates it |

Example `config.yaml`:

```yaml
servers:
  - name: Home
    url: https://music.example.com
    username: jesse
auto_update_firmware: false   # see Automatic firmware updates
# update_check: false         # turns off the new-version notice
# sync_settings_to_card: false  # settings don't travel (see Several computers)
# sync_about_to_card: false     # About me doesn't
# sounds:
#   extra_dir: /home/me/Sleep   # your own sounds (see Sounds); in this computer's profile
agent:
  auto_sync: true
  notify: true
  watch_paths: []     # extra folders where cards get mounted
```

`update_feed` and the default channel are set when the companion is built and
normally don't need changing, so the companion doesn't write them to
`config.yaml`. An `update_feed` saved by an older companion is rewritten to the
`…/releases/latest` form on load (any GitHub release, tag or draft URL of the
same repo). To override the channel, add `channel: beta` or `channel: stable` to
`config.yaml`, or run `quaver config set channel beta`.

### When a sync fails

A failed sync says whose side the problem is on, in the terminal UI, in `quaver sync`, in
`quaver sync status` and in the notification: the cause, how many songs it hit, the first of them, and
what to do. Warnings (the sync finished, but left something undone, such as a playlist that isn't
yours) show in the same places: after the result in `quaver sync`, and in the notification (the first
one, and how many more). The log (`quaver.log` in the log folder, see [Files](#files)) has every failure, marked with its cause
(`server problem: download failed`, …).

| What it says | Whose side | What to do |
|--------------|------------|------------|
| **Server problem:** Navidrome couldn't read this file: `/music/…` | The server: it can't read its own music folder (for example folders that are `drwx------` on a NAS) | Check the music folder permissions on the server: the user Navidrome runs as must be able to read every folder and file |
| **Server problem:** the file is missing on Navidrome's disk, or Navidrome says this song doesn't exist | The server: its library is out of date, or its music folder isn't mounted | Rescan the library in Navidrome, or check its music folder is mounted |
| **Server problem:** Navidrome returned an error (HTTP 5xx) | The server | Check Navidrome's log |
| **Server problem:** Navidrome refused the request (HTTP 4xx), or doesn't support this version of the Subsonic API | The server | Check Navidrome's log; update Navidrome |
| **Server problem:** Navidrome couldn't save the player's changes to the playlist '…', or couldn't create it | The server. The sync stops before it rewrites any playlist file, so your changes stay on the player | Check Navidrome's log; the next sync tries again. To give the changes up, delete (or rename, for a new one) the file in `Playlists/` on the player |
| **Warning: Server problem:** Navidrome won't let you edit '…' (it isn't yours), or won't let you create the playlist '…' | The server: only a playlist's owner can change it. The rest of the sync is done; your changes stay on the player | Make the playlist yours in Navidrome (the next sync sends the changes), or delete its file in `Playlists/` on the player to give them up |
| **Warning: Server problem:** Navidrome didn't star '…', liked on the player | The server | Check that Quaver signs in as your own user (**Servers**) and that the song is in the library; each sync tries again |
| **Warning: Player card problem:** songs liked on the player aren't ones Quaver synced, so they can't be starred | The player's card: those songs weren't put there by the companion | Nothing: they stay liked on the player |
| **Can't reach the server:** can't reach Navidrome at `<address>` (refused, not answering, unknown name, certificate not trusted), or Navidrome stopped sending data | The network or the server | Check that Navidrome is running and this computer is on its network (or VPN); check the address in **Servers** |
| **Can't reach the server:** there's no Subsonic server at `<address>` | The address | Check the address in **Servers** (Navidrome's address, without `/rest`) |
| **Login problem:** Navidrome refused the login, or says this user isn't allowed to do that | The account | Enter the password or API key again in **Servers**; allow downloads for the user in Navidrome |
| **Player card problem:** the card is full, read-only, can't be written, or was removed | The player's card | Deselect some music or lower the reserve; check the card's lock and the player's USB mode; plug it in again |
| **Problem on this computer:** its disk is full, or Quaver isn't allowed to use a file on this computer | This computer | Free some space; check the folder's permissions (it should belong to you) |
| **Quaver bug:** something unexpected went wrong in Quaver | Quaver | Please report it, with the log (its path is shown) |

A song that fails isn't asked for again in the same sync. When most songs fail with the same problem (10 or
more, and 80% of those tried so far), the sync stops early with one summary, not a line per song. A full,
read-only or removed card stops it at the first. The songs that were done are kept, and the next sync carries
on from there.

After a sync that stopped with a server problem or couldn't reach the server, the background agent waits
before trying that card again: 5 minutes, then 15, then every hour, also if you plug the card in again
meanwhile. A sync that finishes with some songs failed doesn't start a wait. When one of the agent's own
syncs works, the wait ends. To try again at once, sync from `quaver` or `quaver sync`.

### Troubleshooting

- **Music stopped by itself and the player went to Home** (for example just after turning it on, or soon after a
  sync): the player was updating its music library with songs a sync added, and that took the memory music plays
  from. It now carries on by itself where it stopped, as soon as the update is done. In Now Playing, it shows
  *Committing database* until then (BACK to browse meanwhile). Each time it happens, the player adds a line to
  `.quaver/playback-stops.log` on the card. Connect the player to a computer and open the file in a text editor
  (in the `.quaver` folder on the card; on a Mac, press Cmd-Shift-. in Finder to see it). A line looks like
  `2026-12-18 10:14:29 up 35s: stopped, playback's memory taken (…): /Music/…/Song.mp3 at 48880 ms; resumed when
  it's free`: when, how long after power on, and the song and position. If music stops by itself and there's no new
  line, it was something else: please tell us when it happened.
- **Firmware doesn't update to the newest beta**: run `quaver install /Volumes/<card>` and read the first lines.
  - `Companion:` should be the Homebrew binary (`…/Cellar/quaver-beta/…` or `/opt/homebrew/bin/quaver`). An
    older `quaver` earlier in `PATH` (check `which -a quaver`) runs older code.
  - `Channel:` should be `beta` for `quaver-beta`. "(config.yaml)" means a `channel:` line in `config.yaml`
    overrides it.
  - "no stable release yet": the stable channel has nothing to install until the first stable release; use the
    beta channel.
  - "HTTP 403 … rate limit": GitHub allows 60 unauthenticated API calls an hour. Wait, or set `GITHUB_TOKEN` (or `QUAVER_GITHUB_TOKEN`).

- **A sync failed**: see [When a sync fails](#when-a-sync-fails). `quaver sync status` shows how the last one ended.
- **The player's USB screen doesn't show the sync** (only *Connected* or *Transferring*): run
  `quaver sync status --usb /Volumes/<card>` while it syncs. It prints the block the player reads: its state
  (*syncing*, with the seq going up from one run to the next), percent, files, song and message. If it says there's
  no status file, or the file isn't 4096 bytes, the firmware on the card doesn't have the USB status screen: update
  it and restart the player. The log has a line for each sync, `usb status: block found` or `usb status: block
  skipped` with the reason, then one for each change of state, one a minute while it syncs, and any write error.
- **"Player card problem: the card's record of what Quaver put on it (.quaver/state.json) was damaged"**: the
  player was unplugged without ejecting it, and the card's filesystem was repaired (Linux logs `FAT-fs ... error`
  and mounts it read-only until `fsck.vfat` fixes it). Nothing to do: the sync carried on. It reads
  `state.json.bak`, the copy before the last save, when `state.json` is cut short or garbled. With both damaged it
  rebuilds the record from what's on the card: songs at the path and size the sync would give them, episodes at
  their path, and the player's `podcasts.state` for which episodes were played, so nothing already there is
  downloaded again. Playlists and favourites start afresh, as on a first sync: nothing missing from the player's
  files is taken as removed. The damaged files are kept as `.quaver/state.json.broken-<time>`; delete them when you
  like. A damaged `device.yaml` is read from `device.yaml.bak` the same way. Eject the player before unplugging it:
  the companion flushes every file it writes to the card, but a card pulled mid-write can still lose the last one.
- **Card not detected**: the companion looks in `/Volumes` (macOS) and
  `/run/media/$USER`, `/media/$USER` and `/media` (Linux). On Linux, Home,
  `quaver sync`, `quaver cards` and `quaver agent status` list the USB disks
  seen and why each wasn't used (not mounted: udisks missing or polkit refused;
  not FAT32; no Quaver on it), with the fix. Only a card mounted somewhere else
  needs its folder in `watch_paths` (or `--device PATH`).
- **"another sync is running on this card"**: another sync holds `.quaver/sync.lock`
  (usually the background agent). Open the card in `quaver` to watch it. A lock left by a
  process that's no longer running on this computer is ignored. A lock held by a running
  process on this computer is never taken over, however long its sync runs. A lock from
  another computer is ignored once it hasn't been refreshed for an hour (a running sync
  refreshes it every 5 minutes). To end a sync on this computer, run `quaver sync stop`.
  A firmware install doesn't need to wait: it pauses the sync (see [Firmware updates](#firmware-updates)).
- **"another sync is using this card and can't be paused"**: the sync holding the card is from an
  older companion, on another computer, or stuck. Nothing was installed. On this computer, run
  `quaver install PATH --force-stop-sync`, which stops it (progress is saved) and installs. A sync
  on another computer has to finish (or be stopped) there.
- **"download failed … no such file or directory"** (in `.quaver/tmp`) or **"context deadline
  exceeded"** in the log: both are fixed. Each sync now keeps its partial downloads in a folder
  of its own, and downloads and transcodes no longer have a 60-second limit (only a stall of
  2 minutes with no data fails them).
- **Not enough space**: lower fill `max_gb`, turn on transcoding, or select
  fewer libraries or playlists.
