### Added

- **System health names a machine that cannot read its libraries, with a Remount button.** When a
  machine's storage check finds its libraries unreadable, System health shows the machine, its path
  map and the cause: the share is not mounted, an empty mount point left by a dropped mount, no
  permission, or files not where the libraries say. A machine learns how its NFS shares are mounted
  while they are, and an administrator can remount a dropped one from the page; where the machine
  cannot mount by itself, the page shows the command to run.

### Fixed

- **A dropped mount no longer fails every file job as permanent.** Thumbnails, fingerprints and
  content hashes of a library its machine cannot read now wait, and resume by themselves once the
  storage check passes again, instead of failing as item_permanent.
