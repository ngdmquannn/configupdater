#!/bin/sh
# Render every diagram in this directory to docs/assets, once for light and
# once for dark backgrounds. Requires d2 (https://d2lang.com).
set -eu
cd "$(dirname "$0")"
for src in *.d2; do
  name=${src%.d2}
  d2 --theme 0 --pad 24 "$src" "../assets/$name-light.svg"
  # On dark backgrounds: darker group fill and a lighter core so it stands out.
  sed -e 's/group-fill: "#F5F7FC"/group-fill: "#161B2E"/' \
      -e 's/group-stroke: "#DCE2F2"/group-stroke: "#2B3555"/' \
      -e 's/core: "#35508E"/core: "#4A66B0"/' \
      "$src" > ".$name.dark.d2"
  d2 --theme 200 --pad 24 ".$name.dark.d2" "../assets/$name-dark.svg"
  rm ".$name.dark.d2"
done
