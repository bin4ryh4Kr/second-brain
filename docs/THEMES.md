# Custom themes

Themes are stored on the server and drawn by every client (web, Mac,
Android). To add one, put a JSON file in `<vault>/.brain/themes/` on the
server (`/srv/brain/vault/.brain/themes/` with the installer). It appears in
Settings → Theme straight away, with the id `custom-<file name>`.

```json
{
  "name": "Salon Pink",
  "dark": false,
  "glow": false,
  "shape": "rounded",
  "colors": {
    "void": "#FFF5F8",
    "base": "#FDEFF4",
    "panel": "#FFFFFF",
    "raised": "#FFF9FB",
    "line": "#F2D3DF",
    "primary": "#D81B60",
    "secondary": "#8E24AA",
    "tertiary": "#5C6BC0",
    "success": "#2E7D32",
    "warning": "#EF6C00",
    "danger": "#C62828",
    "info": "#0277BD",
    "text": "#2A1520",
    "dim": "#6D4C5A",
    "faint": "#B08A99"
  }
}
```

| Key | Meaning |
|---|---|
| `dark` | `true` for light text on dark surfaces |
| `glow` | Neon glows, grid backdrop and HUD corner ticks |
| `shape` | `chamfer` (cut corners) or `rounded` |
| `void` → `raised` | Surfaces: page background, sidebar, cards, raised cards |
| `line` | Borders and dividers |
| `primary` | Links, focus, main buttons |
| `secondary`, `tertiary` | Highlights; agents and wikilinks |
| `success`, `warning`, `danger`, `info` | Status colours (inbox, ideas, errors, chats) |
| `text`, `dim`, `faint` | Body text, secondary text, hints |

Colours must be `#RRGGBB`. Missing or invalid ones fall back to Midnight
(dark) or Daylight (light). Check contrast: body text on `panel` should be at
least 4.5:1. Pull requests with new built-in themes are welcome:
`server/internal/brain/themes.go`.
