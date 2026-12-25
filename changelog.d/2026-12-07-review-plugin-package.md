### Changed

- **Word review runs as the built-in plugin "Review & correct".** The `word_check` stage moved
  into `tv.maktaba.review`, the plugin of the Word review component. Queued checks carry over
  on upgrade, and every word flag, correction rule, vocabulary entry and evaluation set stays
  as it was. Settings lists the plugin's data in four categories. See
  [docs/developers/plugins/first-party.md](docs/developers/plugins/first-party.md).
