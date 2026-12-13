### Added

- **Connect a NAS share from the folder picker.** When you add a library, **Browse…** now says
  when a network share is not connected, instead of showing an empty folder, and **Reconnect**
  mounts it again from there. **Add a network folder** adds an NFS share by its address, with no
  terminal. Where the server cannot mount by itself, the picker shows the command to run.
- **Dropped NAS shares come back by themselves.** The server mounts a dropped NFS share again
  when it starts and every so often after that. You can turn this off in the folder picker or on
  System health.

### Fixed

- **Remount works after a share was mounted by an administrator.** A mount made with `sudo` taught
  Maktaba an option only an administrator can use, so its own Remount then failed. A share is also
  never mounted twice on the same folder, and a NAS that stops answering no longer holds the check.
