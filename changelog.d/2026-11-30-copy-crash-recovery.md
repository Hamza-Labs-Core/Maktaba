### Fixed

- **A machine's copy of the home's database recovers by itself after the home's database
  crashes.** A crash no longer makes the machine copy the whole database again, so the tables
  already copied are kept. A table whose copy stops moving is restarted on its own, and only that
  table is copied again. The home drops a table's copy slot that nothing needs any more, and the
  slots never hold more than half of the database disk's free space.

### Added

- **Copy details on a full machine's card in Machines.** Admins see each table the machine is
  still copying (copying, catching up, or stuck), the changes the home keeps for each of the
  copy's slots against the cap, and **Repair**, which restarts a stuck table's copy and drops
  slots no table needs.
