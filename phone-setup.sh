#!/bin/sh
set -e
A="adb shell"
if [ "$1" = "undo" ]; then
  $A cmd package set-home-activity com.android.launcher3/com.android.launcher3.uioverrides.QuickstepLauncher || true
  $A dpm remove-active-admin dev.deckmon/.AdminReceiver || true
  $A cmd notification set_dnd off
  $A cmd location set-location-enabled true
  $A cmd bluetooth_manager enable
  $A settings put secure wake_gesture_enabled 1
  $A settings put secure doze_enabled 1
  $A settings put system notification_light_pulse 1
  $A settings put system screen_off_timeout 60000
  $A settings put system screen_brightness_mode 0
  $A settings put system accelerometer_rotation 1
  echo "back to normal phone settings"
  exit 0
fi
$A dpm set-active-admin dev.deckmon/.AdminReceiver
$A cmd package set-home-activity dev.deckmon/.DashboardActivity
$A cmd notification allow_dnd dev.deckmon
$A cmd notification set_dnd alarms
$A settings put system notification_light_pulse 0
$A cmd bluetooth_manager disable
$A cmd location set-location-enabled false
$A svc nfc disable 2>/dev/null || true
$A settings put secure wake_gesture_enabled 0
$A settings put secure doze_enabled 0
$A settings put secure doze_always_on 0
$A settings put system screen_off_timeout 30000
$A settings put system screen_brightness_mode 1
$A settings put system accelerometer_rotation 0
$A settings put system user_rotation 1
$A dumpsys deviceidle whitelist +dev.deckmon >/dev/null
$A pm grant dev.deckmon android.permission.POST_NOTIFICATIONS 2>/dev/null || true
$A appops set dev.deckmon SYSTEM_ALERT_WINDOW allow
$A appops set dev.deckmon USE_FULL_SCREEN_INTENT allow 2>/dev/null || true
echo "phone set up as a deckmon screen"
