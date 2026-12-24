#!/bin/sh
set -e
cd "$(dirname "$0")"
SDK=${ANDROID_HOME:-$HOME/Android/Sdk}
BT=$SDK/build-tools/35.0.0
JAR=$SDK/platforms/android-35/android.jar
KEYSTORE=${KEYSTORE:-deckmon.keystore}
export KEYSTORE_PASS="${KEYSTORE_PASS:-deckmon}"

rm -rf build
mkdir -p build/gen build/classes build/dex
"$BT/aapt2" compile --dir res -o build/res.zip
"$BT/aapt2" link -I "$JAR" --manifest AndroidManifest.xml --java build/gen -o build/deckmon.apk build/res.zip
javac -nowarn --release 11 -classpath "$JAR" -d build/classes $(find src build/gen -name '*.java')
"$BT/d8" --release --min-api 26 --lib "$JAR" --output build/dex $(find build/classes -name '*.class')
(cd build/dex && zip -q ../deckmon.apk classes.dex)
"$BT/zipalign" -f 4 build/deckmon.apk build/aligned.apk
[ -f "$KEYSTORE" ] || keytool -genkeypair -keystore "$KEYSTORE" -alias deckmon -keyalg RSA -keysize 2048 \
    -validity 10000 -storepass:env KEYSTORE_PASS -dname "CN=deckmon"
"$BT/apksigner" sign --ks "$KEYSTORE" --ks-pass env:KEYSTORE_PASS --v4-signing-enabled false --out deckmon.apk build/aligned.apk
rm -rf build
ls -l deckmon.apk
