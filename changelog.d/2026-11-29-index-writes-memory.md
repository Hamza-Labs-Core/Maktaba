### Fixed

- **Semantic search indexes much faster on machines with a lot of memory.** The database kept at
  most 4 GB of its data in memory on any machine. On a home with a 31 GB search index, every new
  sentence's vectors were then read from disk, about a thousand pages each, and an index job took
  30 to 100 seconds a batch. A machine on the Strong tier now gives the database a quarter of its
  memory, up to 32 GB (24 GB on a 96 GB Mac). On a scaled copy of that index the writes ran 5
  times as fast. The new size applies when the database next starts.
- **Keyword search's index no longer stalls on its common words.** Every document holds a
  library's common words, and each job held those words' counts locked until it committed,
  including while its worker was busy elsewhere. Other jobs waited for 15 to 50 seconds at a time.
  A document and its word counts are now written in a single statement, so the counts stay exact
  and nothing waits on a busy worker.
- **`/metrics` on the web port says where the metrics are.** It served the app's page, so a
  scraper pointed at `:8088` read HTML. It now answers 404 with the admin address,
  `http://127.0.0.1:9100/metrics`.
