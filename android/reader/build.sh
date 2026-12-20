#!/bin/sh
# Builds reader.jar from Reader.java. It needs a JDK and the Android SDK's build tools and a platform:
#   ANDROID_HOME=~/Android/Sdk android/reader/build.sh
set -eu
cd "$(dirname "$0")"
sdk=${ANDROID_HOME:?set ANDROID_HOME to the Android SDK}
platform=$(ls -d "$sdk"/platforms/android-* | sort -V | tail -1)
tools=$(ls -d "$sdk"/build-tools/* | sort -V | tail -1)
out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT
javac -source 8 -target 8 -Xlint:-options -cp "$platform/android.jar" -d "$out" Reader.java
"$tools/d8" --release --min-api 21 --lib "$platform/android.jar" --output "$out/reader.jar" $(find "$out" -name '*.class')
cp "$out/reader.jar" reader.jar
