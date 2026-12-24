# deckmon

Turns a spare Android phone into a stats screen and music remote for Linux machines. The screen comes on when the main computer boots and goes off when it shuts down.

There are two parts: a small Go agent on each computer and an Android app (Android 8 or newer, no Google services needed).

## Computer

```
cd agent
./install.sh --user
```

On a server without a desktop, run `sudo ./install.sh` instead. That gives you stats only.

Building needs Go 1.22 or newer. Music needs a player that supports MPRIS. The phone speaker needs `pactl` and `parec`, with PipeWire or PulseAudio.

Allow TCP port 47801 through the firewall. The agent announces itself on UDP 47800.

Flags: `-name`, `-port`, `-interval 2s`, `-no-beacon`, `-no-audio`, and `-once` to print one frame and exit.

## Phone

Build the app with the Android SDK (platform 35 and build-tools 35.0.0) and a JDK:

```
android/build.sh
adb install -r android/deckmon.apk
```

Open deckmon and allow the permissions it lists. Computers on the same network appear on their own.

To use the phone only for this, connect it with USB debugging on and run `./phone-setup.sh`. It makes deckmon the home screen, silences notifications, locks the phone to landscape and turns off Bluetooth, location and NFC. `./phone-setup.sh undo` reverts most of that. NFC, always-on display and the battery exemption have to be changed back in the phone settings.

Swipe to change pages, tap another computer at the bottom to switch to it, and hold an empty spot to open settings.

## Phone as a speaker

While a phone is connected, the computer has an extra audio output called "Phone speaker". Pick it in any app or in the sound settings. The button on the music page makes it the default output, and pressing it again goes back to the previous one.

## Security

There is no encryption or password. Anyone who can reach port 47801 can read the stats, control the music and listen to what is sent to the phone speaker. Only use it on a network you trust.

## License

Copyright 2026 DevMatei. Licensed under [GPL-3.0](LICENSE). Commercial use is fine, but if you share a changed version you have to share its source under the same license.
