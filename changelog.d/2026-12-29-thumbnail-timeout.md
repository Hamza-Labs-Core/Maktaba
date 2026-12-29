### Fixed

- **Long videos on a network share get their preview pictures.** Maktaba now jumps to each picture of
  the preview strip instead of reading the whole file. On a busy share, some videos took longer than
  the ten minutes allowed, and the work started again up to five times.
- **On a Mac, a plugin can stop a tool it started.** When a tool took too long, it could not be stopped,
  and the job was wrongly recorded as refused and started again.
