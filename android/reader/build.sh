#!/bin/sh
# Builds reader.jar from Reader.java, and writes both files' hashes to reader.sha256, which a test holds them to:
#   ANDROID_HOME=~/Android/Sdk android/reader/build.sh
# It needs JDK 17 and, from the Android SDK, the platform and the build tools named below: with these the jar comes out
# the same byte for byte. Change one and the jar's hash changes with it, so say so in the commit.
set -eu
cd "$(dirname "$0")"
jdk=17
platform=android-37.0
tools=37.0.0

sdk=${ANDROID_HOME:?set ANDROID_HOME to the Android SDK}
for need in "platforms/$platform/android.jar" "build-tools/$tools/d8"; do
	[ -e "$sdk/$need" ] || { echo "$sdk/$need is missing: sdkmanager \"platforms;$platform\" \"build-tools;$tools\"" >&2; exit 1; }
done
case $(javac -version 2>&1) in
"javac $jdk."*) ;;
*) echo "javac must be JDK $jdk, and is $(javac -version 2>&1)" >&2; exit 1 ;;
esac
out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT
javac -source 8 -target 8 -Xlint:-options -cp "$sdk/platforms/$platform/android.jar" -d "$out" Reader.java
"$sdk/build-tools/$tools/d8" --release --min-api 21 --lib "$sdk/platforms/$platform/android.jar" --output "$out/reader.jar" $(find "$out" -name '*.class' | sort)
cp "$out/reader.jar" reader.jar
if command -v sha256sum >/dev/null; then
	sha256sum Reader.java reader.jar >reader.sha256
else
	shasum -a 256 Reader.java reader.jar >reader.sha256
fi
