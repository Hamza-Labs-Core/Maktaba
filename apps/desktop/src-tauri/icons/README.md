# Bundle icons

`tauri.conf.json > bundle.icon` references the icon set in this directory. The files are cut
by `tools/icons/make-icons.py`, which also writes the web, TV, phone and Apple icons, from two
masters in `tools/icons/source/`:

- `maktaba-art.png`, the icon: a thin brass arch over an open book, lit from above, on navy
  (`#020E1F`). Every size of 64 px and up.
- `maktaba-icon.png`, the flat mark (gold on navy): 16 and 24 px, where the art's thin lines
  vanish, and `tray.png`.

At 32 and 48 px the script uses a crop of the art zoomed in on the arch and book, its light
lifted. `tray.png` (32 px, the flat mark) is the tray and menu-bar icon: `shell.rs` includes it,
and draws the status badges on it (`tray.rs`). To change the icon, replace a master and run:

```bash
uv run --no-project --with pillow python tools/icons/make-icons.py
```

| File | Platform |
|---|---|
| `32x32.png`, `128x128.png`, `128x128@2x.png` | Linux / general |
| `icon.icns` | macOS (Apple's grid: an 824 px rounded square with margins on 1024) |
| `icon.ico` | Windows (16–256 px) |
| `tray.png` | the tray and the macOS menu bar (not a bundle icon) |
