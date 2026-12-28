### Added

- **Choose when background work runs.** Settings → Plugins → **Resource use** has one choice for all
  background work and one for each part: any time, or only when nobody is watching. Search, live TV and
  everything else someone waits on always runs. The queue says when work is waiting for this.

### Changed

- **The content check uses far less of the processor on Macs with Apple Silicon.** The language model no
  longer keeps processor cores busy while the graphics processor works, at the same speed. The check now
  takes two videos at once instead of one for every free slot.
- **Each plugin's page says what starts its work and what it gives.** Whether someone waits on a plugin
  is worked out from that.
