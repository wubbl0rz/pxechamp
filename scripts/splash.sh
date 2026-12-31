#!/bin/sh
# Draws splash/*.png: the built-in pictures behind the boot menu from splash/splash.svg (the
# friends of Weeb: splash/weeb.svg, the cats: web/src/lib/cats), the card of the QR code from splash/card.svg, and what rises beside Flocke from splash/stars.svg.
# Flocke herself is a painting, splash/flocke.webp: this makes the pictures of her, which keep the name of Pixie.
# Needs chromium, ImageMagick and web/node_modules (the font). Commit the pictures.

set -e
cd "$(dirname "$0")/../splash"
for name in Midnight Champ Network Weeb Cats; do
	chromium --headless --allow-file-access-from-files --hide-scrollbars --window-size=1024,768 \
		--screenshot="$PWD/$name.png" "file://$PWD/splash.svg#$name"
	convert "$name.png" -strip -define png:color-type=2 -define png:compression-level=9 "$name.png"
done
convert Cats.png +dither -colors 256 -define png:compression-level=9 PNG8:Cats.png # a quarter of the size, looks the same
for pic in card:185,210 stars:230,185; do
	name=${pic%:*}
	chromium --headless --allow-file-access-from-files --hide-scrollbars --default-background-color=00000000 \
		--window-size="${pic#*:}" --screenshot="$PWD/$name.png" "file://$PWD/$name.svg"
	convert "$name.png" -strip -define png:compression-level=9 "$name.png"
done
# the loading screen: her upper half before a blue light, as her jacket is as dark as the pictures, and faded out below
convert flocke.webp -crop 656x800+0+0 +repage -resize x276 \
	\( +clone -background '#4aa8ff' -shadow 70x7+0+0 \) +swap -background none -layers merge +repage \
	-gravity center -extent 290x285 \
	\( -size 290x245 xc:white -size 290x40 gradient:white-black -append -alpha copy \) -compose DstIn -composite \
	-strip -define png:compression-level=9 pixie.png
# the host of the theme Weeb
convert flocke.webp -crop 656x560+0+0 +repage -resize x228 -strip -quality 90 ../web/src/lib/weeb/pixie.webp
ls -l *.png
