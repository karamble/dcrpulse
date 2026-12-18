# Store assets

The icon and screenshots the app stores show for Decred Pulse. The TrueNAS
package links to them, and so will the ZimaOS one. Umbrel hosts its own
gallery, so `dcrpulse-umbrel/` does not use this folder.

| File | Format |
|------|--------|
| `icon.svg` | 256 x 256, the mark inside a 36 px margin so rounded store tiles do not clip it |
| `icon.png` | 512 x 512, rendered from `icon.svg` |
| `screenshot-1.png` to `screenshot-5.png` | 1280 x 800 (16:10): Node, Wallet, Bison Relay call, DEX, Treasury |

TrueNAS copies these to its own CDN when the app is submitted. ZimaOS reads
them from the links in the app's compose file.
