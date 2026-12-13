package winres

import _ "embed"

// IconPNG is also available in development builds without generated .syso files.
//
//go:embed icon_256x256.png
var IconPNG []byte
