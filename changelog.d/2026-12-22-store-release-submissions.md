### Added

- **Maktaba's releases can submit Maktaba's own plugins to the plugin store.** A release signs
  each request with Maktaba's developer key. A person reviews a plugin's first version and any
  version that asks for more; other versions are approved once their checks pass.

### Fixed

- **The plugin store accepts all of Maktaba's own plugins.** Its checks refused several of them
  by rules meant for other developers' plugins.

### Security

- **The plugin store signs only the package it checked.** A package replaced after its upload is
  now refused.
- **A plugin with an open malware or data-misuse report always goes to a reviewer.** Its updates
  are no longer approved automatically.
