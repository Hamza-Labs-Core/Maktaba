# System health

See at a glance whether Maktaba is working, and if not, what is wrong and what to do: its services, workers, dependencies, Plex, queues and Live TV, its processes, free disk space and the version you run. Only administrators see this page.

## What it is {#what-it-is}

[Administration → System health](/admin/health) collects the health of every part of Maktaba on one page. It refreshes by itself every 30 seconds (**Auto-refreshes every 30s**).

- **The banner** at the top: **All systems OK**, **Degraded** or **Down**, with the reason. It is Down only when a core part is down: the API, the database, every worker, or streaming while channels are on air. Anything else that is not OK makes it Degraded. When it is Down, **System health** in the menu shows a red dot.
- **Services**, **Workers**, **Dependencies**, **Integrations** and **Queues & TV**: one tile per part, green (OK), yellow (Degraded) or red (Down), with a one-line reason, when it was last checked and **Learn more**, which opens its entry below. See [Each part](#items).
- **Overall status**: one word for the whole server.
- **Disk free**: free space on the server's data disk.
- **Queue depth**: how many jobs wait to be processed.
- **Transcribe budget left**: shown only when a paid transcription budget is set.
- **TV**: machines online, channels on air, failovers in the last 24 hours, and whether remote viewing is ready.
- **Services**: one card per service, each with its own status and checks.
- **Processes**: the API, **Live TV and streaming** and the **Processing pipeline** processes, how long they have run, how often they restarted, and **Recent crashes**.
- **Caches**, **Performance budgets** and **Version** (version, build, build date and the database **Schema revision**).

## How to use it {#how-to-use}

### See what is down {#see-what-is-down}

1. Open [Administration → System health](/admin/health).
2. Read the banner. **All systems OK** means every part answers and is fine.
3. If it says **Degraded** or **Down**, it names the parts that are not OK. Find their tiles: yellow or red, each with its reason.
4. Press **Learn more** on a tile to read what that part is and what you can do.
5. Check **Processes** for a process that is **Restarting**, **Failed** or in a crash loop.

### Workers kept as history {#worker-history}

A worker that restarted gets a new name; its old record stays behind. When a newer worker runs on the same machine, or the old one has been silent longer than **Forget a worker after (hours)**, the old record is listed under **History** in grey. It is never counted as a failure.

### Change when a part turns yellow or red {#change-thresholds}

The limits are rules: open [Settings → Rules → System health](/help/rules#system-health). **Heartbeat late after** and **Heartbeat gone after** decide when a worker or streaming machine is late or gone; **Database slow from** when the database is slow; **Dependency check stale after** when a dependency check is too old; **One check waits** how long the page waits for each part.

### Find the version you run {#find-the-version}

The **Version** card shows the version number and build. Give these when you report a problem. To see each machine's version, open [Machines](/help/machines).

### Read the details behind a problem {#read-details}

The page shows states, not logs. To see why something fails, open [Logs](/help/logs) and filter by **Error**.

## What the states and messages mean {#states}

### Services {#service-states}

- **Operational**: the service answers and its checks pass.
- **Degraded**: it answers but a check fails, or its state is unknown. It may work partly.
- **Down**: it does not answer, or a check failed hard. When the whole page cannot reach the server, **Overall status** shows **Down**.
- **Did not answer in time**: the part did not answer within **One check waits** (2 seconds). It is shown yellow, or red for the database.

### Processes {#process-states}

- **Running**: up and answering.
- **Starting**: just started; it is coming up.
- **Not responding**: running but its health check fails (**failing (N in a row)**). Maktaba restarts it if it stays that way.
- **Restarting**: it stopped and Maktaba waits a moment before starting it again (**Next restart**).
- **Failed**: it could not be kept running.
- **Stopped**: it was stopped on purpose.
- **Crash loop**: it keeps exiting soon after it starts. The other processes keep running, and this one is retried slowly.
- **Recent crashes** lists why each stop happened: **exited with code N**, **killed by …**, **stopped responding and was restarted**, or **could not start**.

### Each part {#items}

Each tile is one part of Maktaba. What each one checks, and what to do when it is not OK:

### API {#item-api}

The server this page talks to, with its version and how long it has run. If you can read the page, it is up.

### Database {#item-postgres}

Maktaba's Postgres database: does it answer, and how fast (**Database slow from**, 250 ms). It also says whether this server is the primary and how many replicas stream from it, when Postgres lets Maktaba see it. **Down** makes the whole page Down: nothing works without the database. Check that Postgres runs and that the disk is not full.

### Streaming {#item-streaming}

The streaming service that plays videos and airs the channels: does it answer at its address, how many channels are on air and how many encoder sessions run. Down while channels are on air makes the whole page Down: the channels are off the air. On the Mac, **Pause server** then **Resume server** restarts it.

### Pipeline {#item-pipeline}

The processing pipeline's search port, used for searching by meaning. When it does not answer, search still finds words. **Not configured** means this server was started without its address.

### Process {#item-process}

A process maktaba-server runs (the API, streaming, the pipeline): **Running**, restarting, failed or in a crash loop. See [Processes](#process-states).

### This machine's load {#item-host-load}

How busy the computer that runs Maktaba is: its load (how much work wants the processor, averaged over the last minute) beside its number of cores. Shown on a Mac or Linux server; Windows keeps no such figure.

- **Load … on … cores**: fine.
- **This machine is overloaded**: the load has been more than twice the cores for both the last minute and the last five minutes. Everything on the machine is slow while this lasts: jobs take longer, pages open slowly, and the database may stop answering in time. The line names the programs **using the most CPU** when Maktaba could list them. If one of them is not part of Maktaba (another app, a build, a backup), close it or find out why it runs; if it is Maktaba's own work, pause the queues on [Processing](/queue) until the machine recovers. Maktaba stops no program by itself. The notice clears a minute or so after the load goes. On Linux a share or disk that stopped answering can raise the load too, with the processor idle.

### This machine's disks {#item-disk-space}

The free space of the disk with Maktaba's data (the library database, its backups, the models, the caches) and of the startup disk, where the operating system keeps its swap. When both are one disk, one line shows it.

- **… GB free of … GB**: fine.
- **Low** (yellow): less than a tenth of the disk is free (between 10 and 50 GB, whatever its size). **Full** (red): less than 3% (between 3 and 15 GB).
- **Data disk** low or full: the database stops writing when it fills, and every job fails. Keep fewer backups or move them to another disk, clear Maktaba's caches (the **Caches** card on this page), or move Maktaba's data to a larger disk, all on [Storage & discovery](/settings/storage).
- **Startup disk** low or full: macOS (and Linux and Windows) keeps its swap here. When it cannot grow, the machine runs out of memory and slows down, and the database can crash. Empty the Trash and clear Downloads and other apps' caches. On a Mac, also remove old iOS simulators and Xcode's DerivedData, and Time Machine's local snapshots (`tmutil listlocalsnapshots /`).

Maktaba deletes nothing by itself. The line clears at the next check once there is room.

### Video files {#item-file-check}

Whether each video file still holds what Maktaba read when it added it. The home reads the start and end of every file about once a week, a few files at a time.

- **No damaged file found**: fine.
- **Video files may be damaged**: the start, the end or the size of these files changed while their date did not, and two reads agree. A disk that is failing does this. Play the file: if it is broken, put back a good copy from your backup, and check the disk it is on. If you changed the file yourself with a program that keeps the old date, nothing is wrong with it. The file is read again every day, and the line clears once it holds what Maktaba read, or once a scan has read a file with a new date.

The check does not read the middle of a file, and it never changes, moves or deletes one. A file that was edited or replaced has a new date, and is not listed: the next scan reads it.

### Components {#item-components}

The parts of Maktaba you can turn on and off (transcription, Live TV, YouTube and the rest), on every machine. Only a part that **failed**, or stayed **degraded** for more than 10 minutes, needs a look. A part you turned off or stopped, or one waiting for a part you turned off, is your choice and never counts. Open [Components](/settings/components) to see why a part failed and to start it again.

### Plugin runners {#item-plugin-runners}

Maktaba's own plugins run their stages in sandboxed runners, with no database password and no secrets. A runner that **failed** (it kept exiting soon after starting, or its sandbox cannot start) leaves the stages set to run as plugins in it running in the worker, outside their sandbox. No job is lost and nothing stops, but the stages do not have the protection the sandbox gives them. The line names the machine, the runner and how many stages run in the worker meanwhile. A runner that is idle, held or restarting is not counted. Maktaba tries a failed runner again a few times, then leaves it down until it is started again: read its error in the machine's log, then start **Plugin runners** again on [Components](/settings/components). [Plugins](/settings/plugins) shows the same warning.

### Workers {#item-workers}

All workers together: how many are online. **Down** when no worker runs: nothing is processed. Start the pipeline (or the Mac app) on at least one machine.

### Worker {#item-worker}

One worker on one machine: its role (**main** or **transcription**), when it last reported, and what it is running now. **Late** after **Heartbeat late after** (60 s), **Gone** after **Heartbeat gone after** (300 s). A gone worker's machine may be asleep, off or disconnected. See [Workers kept as history](#worker-history).

### Streaming machine {#item-streaming-host}

A machine that airs channels: online, draining, switched off, unable to take channels, or without a heartbeat. See [Machines](/help/machines).

### Way to the home {#item-machine-path}

Whether each joined machine reaches the home directly, or through another device on the network. **OK** when the home sees the machine's connections come from the machine's own address, or when the machine reaches the home through the cloud relay as it is set up to. **Degraded** when they come from another device's address: the machine's copy of the database and its media then go through that device, which slows them and stops them whenever that device stalls. A machine on an older release, or one whose connections the home has not seen yet, has no line. See [A machine reaches the home through another device](/help/machine-network).

### Dependency {#item-dependency}

Something jobs need that Maktaba checks every minute (Queue health): the language model at the Tag check address, each library share, the free disk space and the database's shared memory. **Down** while it is not available: jobs that need it wait instead of failing and start again by themselves when it is back. **Stale** when no check ran for a while: the worker that runs the checks may be stopped. See [Failure classes](/help/failures#classes).

### Plex Live TV {#item-plex-livetv}

Maktaba's tuner in Plex: Plex answers, the tuner is registered, the channels are in sync, and the last error. See [Plex](/help/plex). On the Mac app, Plex on your network that does not answer with "no route to host" usually means macOS keeps Maktaba off the Local Network: see [Local Network](/help/mac-app#local-network).

### Update check {#item-update-check}

Whether Maktaba can read the list of releases on GitHub, which it checks every 6 hours to find updates. Shown once the first check has run.

- **Updates are checked every 6 hours**: fine.
- **The last update check failed**: one check failed (GitHub was busy, or the network dropped). It is tried again in 6 hours. Nothing to do yet.
- **Can't check for updates since …**: two or more checks in a row failed, with what they failed on. While this lasts the server does not see new releases, and can only update to one it already knew. Open [Updates](/admin/updates) for the details, and see [Can't check for updates](/help/updates#check-failing).

### Folder access {#item-host-access}

Whether the server can read each library folder, tried every time the page refreshes. Shown when maktaba-server runs the server (the Mac, Windows and Linux apps), not for a Docker install. One tile for all the folders, and one per folder:

- **Can be read**: fine.
- **macOS does not let Maktaba read this folder**: Maktaba has no Full Disk Access, or the server started before you turned it on. Turn it on in System Settings → Privacy & Security → Full Disk Access (click **+** and choose Maktaba in Applications if it is not listed), then choose **Pause server** and **Resume server** in the menu bar. See [Permissions](/help/mac-app#permissions).
- **No permission to read this folder** (Windows, Linux): the account the server runs as cannot read it. Give that account read access to the folder.
- **The volume is not mounted** / **The share is not mounted**: the NAS share is not connected on this machine. Connect it (on a Mac it appears in Finder under Locations), then wait for the next check.
- **The folder does not exist**: it was moved, renamed or deleted. Put it back, or change the library to its new place.
- **Did not answer**: the read is still waiting, often a NAS that is asleep or disconnected. Maktaba keeps one read waiting per folder and shows its answer when it comes.

### Library storage {#item-storage-check}

Whether each machine can read its libraries through its path map. Every machine's pipeline checks it every 5 minutes, by opening a few files of each library. When it fails, the tile names the machine, its path map and the cause:

- **Empty folder, not a mount point**: the share's mount dropped and left its mount point behind (an NFS mount made by hand does not come back after a restart). The folder still opens, with nothing in it.
- **The folder is not there**: the share is not mounted.
- **No permission**: the machine may not read the folder (on a Mac, Full Disk Access).
- **There, but without the files**: the folder is mounted, but the libraries' files are not in it. Check the path map on [Machines](/help/machines).

While a machine cannot read its libraries, the jobs that open their files on it (thumbnails, fingerprints, content hashes) wait instead of failing, and resume by themselves once the check passes again.

**Remount**: while an NFS share is mounted, the machine learns how (the server, the export and the options). When the mount drops, **Remount** asks the machine to mount it again the same way; it takes the request within 30 seconds and the tile shows the outcome. Only administrators can remount, and Maktaba never mounts over a folder that has files and never unmounts anything. A Mac can do it without an administrator. On Linux mounting needs one: the tile shows the command to run. An SMB share needs its password, which Maktaba does not keep: connect to it again on that machine. If the machine never saw the share mounted, give the NFS server and export on the tile.

The machine also does this by itself when it starts and every so often after that, waiting longer after each failure. Turn off **Connect dropped shares again by themselves** on the tile if you would rather do it yourself. The same share can be connected from the folder picker: see [Folders on a NAS](/help/library-management#network-folders).

### Queues {#item-queues}

The processing queues' health: how many are failing, how many wait on a dependency and how many items need you. **Learn more** on a failing queue: [Queue tile turns Failing](/help/failures#tile-failing); the items: [Failing items](/queue/failures). If workers are up but do not run their jobs, the tile says **… workers are not running their jobs** (or **no worker is running**): open [Processing](/queue) to see which and restart them; see [Some workers are not running their jobs](/help/processing#workers-stalled).

### Channels on air {#item-tv-channels}

How many channels are on air, and any that stopped reporting. See [Live TV](/help/live-tv-admin).

### TV change {#item-tv-change}

The TV change that is open. **Waits for your approval** when it was checked and is ready: open it and approve it. See [TV changes](/help/tv-changes).

### Live TV slot {#item-tv-slot}

The slot that airs the channels now (staging, Epic 33): healthy while it reports every few seconds. **The TV runs in one process** when slots are off.

### TV tuner {#item-tv-tuner}

The tuner Plex and other apps use: on or off, and how many of its tuners are in use. **Every tuner is in use**: one more viewer is refused; raise the tuner count on the [Live TV](/help/live-tv-admin) page.

### TV line {#tv-line}

- **remote viewing ready** / **off** / **not set up** / **has a problem**: the state of watching Live TV away from home. See [Remote TV](/help/remote-tv).

## FAQ {#faq}

### Can I restart a process from this page? {#faq-restart}

No. Maktaba restarts a stopped or stuck process by itself. The page shows how often it did and why. On the Mac app use **Pause server** and **Resume server** in the menu bar; see [The Mac app](/help/mac-app).

### Why is the Processes card empty? {#faq-processes-unavailable}

It shows _Process supervision is not available_ when Maktaba is not run by its own server launcher (for example in a container). The other cards still work.

### What is Queue depth? {#faq-queue-depth}

The jobs waiting in the processing queues. A large number while the library is being scanned is normal. See [Processing](/help/processing).

## When something goes wrong {#troubleshooting}

### Overall status Down {#overall-down}

- **What it means:** the page could not reach the server's health check, or a core service is down.
- **Does Maktaba fix it itself?** It restarts crashed processes by itself and the page checks again every 30 seconds.
- **What you can do:** wait a minute. If it stays down, open [Logs](/help/logs) and look at the errors, or restart the server (on the Mac, **Pause server** then **Resume server**).

### A service is Degraded {#service-degraded}

- **What it means:** the service answers but one of its checks fails, for example a connection it needs.
- **Does Maktaba fix it itself?** Usually yes, once the thing it waits for answers again.
- **What you can do:** read the reason on the card. For Plex or storage problems see [Failures](/help/failures).

### Crash loop {#crash-loop}

- **What it means:** a process keeps exiting soon after it starts.
- **Does Maktaba fix it itself?** It keeps retrying, more slowly each time. The rest of Maktaba keeps running.
- **What you can do:** read **Last crash** and the process's errors in [Logs](/help/logs). A recent update or a full disk are common causes; check **Disk free**.

### Could not load this section {#section-error}

- **What it means:** one card could not get its data. The rest of the page is fine.
- **Does Maktaba fix it itself?** Yes. The page tries again every 30 seconds.
- **What you can do:** wait for the next refresh. If one card always fails, report it with the version shown on the page.

### Disk free is low {#disk-low}

- **What it means:** the server's data disk is almost full. Processing, transcription and the database need room.
- **Does Maktaba fix it itself?** No.
- **What you can do:** free space on that disk, or move large files off it.
