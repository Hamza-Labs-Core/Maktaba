# Rules

The rules decide how Maktaba finds shows, tags them, plans the channels and runs the TV. You find them in [Manage → Rules](/settings/rules).

## What it is {#what-it-is}

The rules page has one tab per section (Channels, Detection, Tagging, Maktaba TV, Updates and so on). Each section groups its settings under headings. Every setting shows its name, a short explanation and its built-in default.

Only what you change is saved. Everything else keeps the built-in default, so a new Maktaba version can improve a default you never touched. A change applies from the next time its step runs.

Only admins can change the rules. Other users see the same page read-only.

## How to use it {#how-to-use}

### Find a setting {#find-a-setting}

1. Open [Manage → Rules](/settings/rules) and pick the section tab.
2. Type in the **Find a rule** box. It matches the setting's name, its explanation and its group, in the open tab only.
3. If nothing shows, you see "No rule matches …". Try another tab or a shorter word.

The tab label shows how many settings of that section are **changed** and **unsaved**. Each heading inside a section shows the same counts, so you can fold groups away with **Collapse all** and open only what you need.

### Change and save {#edit-and-save}

1. Edit the value. The setting is marked **unsaved**.
2. Fix anything marked in red. **Save** stays off while a typed value is wrong ("Fix n setting(s) marked below before saving").
3. Press **Save**. You see "Saved. n rule(s) differ from the defaults."

**Discard changes** drops every unsaved edit of the open section. **Undo change** on one setting drops just that edit. Your edits stay while you move between tabs, until you save or discard them.

Some settings are lists: type a value and press Enter or a comma to add it. Some are tables: use **Add row**, and the row menu to duplicate or remove a row.

### Go back to the default {#reset-to-default}

A setting you saved earlier is marked **changed**. Press **Back to default** next to it. It is saved at once and you see "Back to the default."

### TV settings go through TV changes {#tv-settings-staging}

When **Stage every TV change** is on (section [TV staging](#tv-staging)), a save in **Maktaba TV** or **Maktaba TV output** does not go on the air straight away. You see "Saved to draft change #n" and an **Open the change** link. The change is checked and goes on the air when it is approved on the [TV changes](/help/tv-changes) page. Until then the rules page keeps showing the values on the air.

### Previews on some tabs {#preview-panels}

- **Channels**: **Preview channels** plans the channels with the saved settings and shows what would be added, removed or changed. Nothing is written. Save first: the preview never uses unsaved edits.
- **Channel strip**: ready-made colours and a live preview of the strip with your edits, saved or not.
- **Maktaba TV away from home**: this month's remote use and spend.

## The sections {#sections}

Each entry says what the section decides and which settings people change most.

### Channels {#planner}

Decides which channels exist and how their days are built: themes, day parts, slots, filler and the Quran channel. Groups: Channels, Grid and slots, Ramadan, Programmes and filler, Fillers, Quran at dawn and Friday khutbah, How often shows air, Quran channel, Prime time, Schedule and look.

- **Themed channels** is the list of theme channels: number, names, the topics and audiences each one takes, and what it never takes.
- **Channels (most)** caps the lineup (20). **Days without a repeat** (30) decides how much content a channel needs: lower it and smaller themes get a channel.
- **Day parts** sets the windows of the day, and **Presenter channels** gives a large presenter his own channel.

Use **Preview channels** before you save big changes. See [Channel editor](/help/channels) and [Filler pools](/help/filler).

### Grouping {#groups}

Decides how leftover videos become clip collections, stand-alone programmes, promos and the questions and fatwas group. **Clip up to (min)** (9) splits clips from stand-alone programmes. **Question / fatwa phrases** and **Promo words** are lists of title words. Changes show in [Series](/help/series) and in the filler the channels use.

### Detection {#detect}

Decides how shows, seasons and talk shows are found from titles and playlists. Groups: Names and playlists, Seasons, Matching loose videos, Ongoing programmes, Talk shows.

- **Words that never name a show** stops common words ("full", "hd") from becoming a show name.
- **Smallest season (episodes)** (3) and **Shortest episode (s)** (180) decide what counts as a season and an episode.
- **Match score** (0.62) decides how sure Maktaba must be to put a video with no playlist into a season.

A change shows the next time detection runs. See [Series](/help/series) and [Stages](/help/stages#detect).

### Tagging {#tag}

Decides the topic, format, audience and occasion tags of each show, and what transcripts add. Groups: Evidence weights, Tags, Transcripts, Recitation in transcripts. **Lowest tag score** (0.3) drops weaker tags; raise it for fewer, surer tags. The weights decide how much the name, playlists, episode titles and transcripts count. Tags decide which channel a show lands on. See [Stages](/help/stages#tag) and [Transcription](/help/transcription).

### Tag check {#tagcheck}

A local language model (Ollama) reads each series' name and episode titles and says what it is about. Tags it does not confirm are weakened. **Check tags with a model** turns it on or off. **Model server (Ollama)** and **Model** must point to a server that runs a model that reads Arabic well. **Check clips too** also checks short videos used as filler. See [Stages](/help/stages#check-tags).

### Books {#books}

A lesson series that explains a book (for example a commentary on Bulugh al-Maram) takes its topics from that book. **Look up the books series explain** searches the encyclopedia (Arabic Wikipedia by default). A book not found is searched again after 30 days. See [Stages](/help/stages#books).

### Maktaba TV {#tv}

Decides how Maktaba's own channels air: the filler between programmes, the Ramadan grids, live broadcasts, loudness and how far ahead the guide reaches. People most often change **Live broadcasts** (a live stream a channel carries at set times), **Hijri date adjustment** (when Ramadan starts a day earlier or later where you are) and **Guide days ahead** (7). While [TV staging](#tv-staging) is on, a save here becomes a draft TV change. See [Live TV administration](/help/live-tv-admin).

### Maktaba TV output {#tv-output}

Decides how a channel on air is encoded. **Video encoder** (auto picks the hardware encoder when it works), **Picture size** (1920x1080) and **Video bitrate (kbit/s)** (6000 suits 1080p, 3000 suits 720p) set the picture. **Channels on air at once** limits each streaming machine. A lower bitrate saves upload, which matters for viewers away from home. While [TV staging](#tv-staging) is on, a save here becomes a draft TV change. See [Live TV administration](/help/live-tv-admin).

### Maktaba TV machines {#tv-cluster}

Decides which machines encode channels and how the home spreads them. **Other machines may stream** is off by default; each machine also needs "Stream on this machine" on the Live TV page. **Where channels go**: home_first fills the home first, balanced always uses the machine with the most room. **Move channels off a machine that stops** keeps a watched channel going elsewhere. See [Machines](/help/machines) and [Live TV administration](/help/live-tv-admin).

### Maktaba TV away from home {#tv-remote}

Decides who may watch channels away from home through Cloudflare Stream, and the limits. **Who may watch away from home**: all signed-in users, admins only, or the users listed. **Remote streams per user** (2) and **Remote channels at once** (22) cap use. **Monthly budget (USD)** (10) and **At 100 % of the budget** decide what happens when the money runs out: refuse new remote viewers, or only warn. The tab shows this month's use. See [Watching away from home](/help/remote-tv).

### Simulcast {#tv-simulcast}

Decides whether channels are also sent on to YouTube, Facebook or any RTMP address. **Simulcast to YouTube, Facebook and RTMP** is off by default and needs Cloudflare Stream. **Output-hours a month** (60) caps the cost: one always-on output is about 720 hours a month. You attach destinations to a channel on the Live TV page. See [Simulcast](/help/simulcast).

### TV staging {#tv-staging}

Decides how TV changes reach the air. **Stage every TV change** (on) prepares each lineup, schedule, settings or art change next to what is on the air, and checks it. A change a person made always waits for an admin's approval (**A second admin approves** makes it someone other than its author). For an automatic change (the lineup plan, the scheduler, an update's streaming software) you pick, for each kind, immediate (it goes on as soon as it is checked, the default) or quiet_window (it goes on in the **Quiet window**, 03:00-05:00 by default). **When a channel switches**: boundary waits for the end of the programme on the air. **Roll back automatically** and **Hot standby** protect the air after a switch. See [TV changes](/help/tv-changes).

### Channel strip {#tv-strip}

The news-style bar across the picture: what is on now and next, and a clock. **Show the strip on every channel** is off by default. The tab has ready-made colours and a live preview. **Long titles** chooses pages that take turns, a cut title, or a scrolling ticker. **When** shows it always, or at each programme's start and every few minutes. **Clocks** lists the cities the clock rotates through. See [Channel editor](/help/channels).

### Finding metadata {#enrich}

Decides how **Find metadata** and **Search again from what Maktaba knows** work: Maktaba's own knowledge, a web search and a language model, and the daily caps. **Find metadata for new videos by themselves** is off by default. **Web search** and **Language model** choose the helpers. The daily caps (searches, pages read, model questions, spend) stop the web part until the next day. **Accept matches by themselves from (confidence)** is 0 (off) by default. See [Finding metadata](/help/metadata).

### Display titles {#display-titles}

Decides the short, clean on-air titles of the guide and the channel strip: no channel names, hashtags, emojis, links or dates. **Longest title (characters)** (0: no limit) cuts long titles at a word. **Words removed** and **Patterns removed** list what is taken out. **Show the episode number** adds the episode label. A title you set by hand on a video always wins. See [Finding metadata](/help/metadata#display-titles).

### Exact dates {#exactdates}

**Fetch exact upload dates** (off by default) asks YouTube for the exact date of series videos whose date is only known to the month. Exact dates help Maktaba see whether a show is daily or weekly. It is slow on purpose; **Seconds between requests** sets the pace. A YouTube bot check stops the run and the next run carries on; **Use a signed-in browser** can help. See [YouTube bot check](/help/failures#youtube-bot-check).

### Plex Live TV {#plexlive}

Decides how Maktaba's channels appear in Plex. **Add Maktaba to Plex by itself** is off: then only the **Add Maktaba to Plex** button does it. **Refresh the guide in Plex** and **Refresh the channels in Plex** (both on) keep Plex up to date. Set **Tuner address for Plex** when Plex cannot reach Maktaba at its public address. **Check Plex's channel list every (min)** (15; 0: off) checks that another program (dizqueTV's Plex refresh) has not replaced Maktaba's channels in Plex and puts them back; after **Warn after this many restores in a row** (3) restores, each within **Restores count as in a row within (hours)** (24) of the previous, the Plex card advises turning off dizqueTV's channel mapping (see [Plex](/help/plex#channel-map-drift)). See [Plex](/help/plex).

### Broken files {#repair}

**Repair broken downloads** (off by default) downloads again a YouTube file that cannot be read, checks it and swaps it in. **Keep the broken file** keeps the old one beside it. **Tallest picture** (1080) and **H.264 first** decide what is downloaded. See [Failures](/help/failures#ffmpeg-decode).

### Extension relay {#relay}

Other machines reach Plex through the home, which adds the Plex sign-in so it never leaves the home. **Relay extension calls for machines** (on) turns this on; off, other machines cannot reach Plex. The other settings limit how many calls each machine may make. See [Machines](/help/machines) and [Plex](/help/plex).

### Canonical share paths {#storage}

The home records the storage servers (NAS) it mounts and rewrites stored file paths to one form every machine understands. **Convert paths automatically** and **Register storage servers** are on. While paths are rewritten, the steps that read or write the shares pause (**Pause these pools**); the rest keeps running. A backup is taken first. See [Machines](/help/machines).

### Updates {#updates}

Decides how new releases are installed. **Install updates automatically** (on) installs in the **Quiet window** (03:00-05:00), the home first, then each machine. **Release channel**: stable or beta. **Release age before installing** (24 hours) skips releases that get pulled. **Stay at or below version**, **No automatic update before** and **Skipped versions** hold updates back. See [Updates](/help/updates).

### Machines {#cluster}

Decides how the machines of your cluster act as one Maktaba. **Home unreachable after (s)** (30) is how long a machine waits before it stops serving signed-in pages when it cannot reach the home. See [Machines](/help/machines).

### Transcription {#transcription}

Decides which machines transcribe. While the second listen is on, only the machines that run it (the Mac, and a PC whose NVIDIA GPU holds it beside Whisper) transcribe, so every transcript has it. **Transcribe without the second listen** (off) lets the other Windows and Linux machines transcribe too, with Whisper alone: faster, and a machine that runs the second listen gives those transcripts theirs later, a few at a time, after the new files. See [Transcription](/help/transcription#faq-windows).

**Second-listen tries per transcript** (6), **Wait after a try (hours)** (1) and **Longest wait between tries (hours)** (24) decide how a machine that runs the second listen gives a transcript made without it another go when it cannot give it its own: the wait counts from the end of each try and doubles after each, and after the last try the transcript is left as it is. It gets its tries again by itself with a second-listen model the home has not used before, or when a machine runs the second listen on a GPU, driver or packages the home has not seen; a try that found no room on the GPU does not count. Raise **Try the stopped transcripts again (round)** (0) by one to give them all their tries again yourself. Deleted and missing videos are not tried.

### Light Arabic transcription {#tinyasr}

Decides which machines write down Arabic speech with the small TinyASR model, while the **Light Arabic transcription** plugin is on. **Machines that use it** (small): `small` is the machines whose Whisper is small, base or tiny, and `all` is every machine that has it installed. This is about whole files: the second listen asks it for help on every machine that has both. Transcripts already made stay as they are. See [Transcription](/help/transcription#faq-light).

### Queue health {#queue-health}

Decides how often a failure is tried, what waits instead of failing, and when a queue turns red. See [Failure classes](/help/failures#classes).

- **Tries of a passing failure** (5): how many times a passing problem (a NAS timeout, a partial read) is tried before the item needs you. A step that runs once by design keeps its one try.
- **Check every (seconds)** (60) and **Check waits (seconds)** (5): how often the model, the shares and the free disk space are checked, and how long one check waits. **Waiting jobs retried after (hours)** (24): a waiting job is tried again after this even if no check released it.
- **Free disk needed (GB)** (5): below this, jobs that ran out of disk keep waiting. **Shared memory wait (minutes)** (10): how long jobs that ran out of Postgres shared memory wait.
- **Look back (hours)** (6), **Failures that stay neutral (share)** (0.02) and **Red from (jobs)** (10) decide when Maktaba counts a queue as failing: only when many recent jobs fail the same new way. A queue tile turns **Failing** only then; a few failed items show as a small count instead. See [Queue tile turns Failing](/help/failures#tile-failing).
- **Failure classes**: rows of a signature (the start of a failure's cause code, for example `nas_timeout` or `model_unavailable`) and a class (transient, item_permanent, unknown, dependency:… or resource:…). They are checked before the built-in classes.

### System health {#system-health}

Decides when the [System health](/help/system-health) page turns a part yellow or red.

- **Heartbeat late after (seconds)** (60) and **Heartbeat gone after (seconds)** (300): a worker or streaming machine silent this long is late (yellow), then gone (red). When every worker is gone the whole page is Down.
- **Forget a worker after (hours)** (24): a worker silent this long is kept as history, never a failure. A worker replaced by a newer one on the same machine is history at once.
- **Database slow from (ms)** (250): a database round trip slower than this shows the database as slow.
- **Dependency check stale after (seconds)** (600): a check of the model, a share or the disk older than this shows as stale.
- **One check waits (ms)** (2000) and **Reuse an answer for (seconds)** (5): how long the page waits for each part, and how long an answer is reused.

### Word review {#word-review}

The home's defaults for [word review](/help/word-review); each library may set its own in Manage libraries.

- **Check new transcripts** (on) and **Check existing transcripts** (on): older transcripts are checked from their text alone, at the lowest priority, only while nothing waits to be transcribed.
- **Sensitivity** (normal): low asks about fewer, surer words; high about more.
- **Most words per hour of audio** (40, from 10 to 200): the rest are kept, skipped.
- **Reasons switched off** (none), and a **Note for reviewers** shown at the top of the queue.

### Search {#search}

How the [Search](/help/search) page groups its results per video, pages them and keeps them.

- **Passages under each video** (3): the best passages "In transcripts" shows under a video; "Show all" lists the rest.
- **Videos per page (grid)** (24) and **Videos per page (list)** (20): one page of "In titles" or "In transcripts".
- **Passages per page** (20): what "Show all" and a video's matches page load at a time.
- **Most videos per list** (500): a search keeps at most this many videos in each list, best matches first; their match counts are always complete.
- **Passages a meaning search finds** (200): how many passages the meaning (semantic) search asks for before grouping them per video.
- **Keep results for (minutes)** (15): a search's results are kept this long after their last use, so their order stays the same while you page through them. Every page you open starts the time again; after that the search runs again.
- **Recent searches kept** (20): each user's Recent searches list. The query stays after its results are no longer kept.

[AI mode](/help/search#ai-mode):

- **AI mode** (on): the Search page's AI mode, which answers a question from the library's passages; off, it says an admin turned it off.
- **Passages AI mode reads** (30): the best passages, with the lines around each, the language model is given for one question.
- **AI mode's language model** (empty: the tag check's): the model AI mode asks, on the tag check's model server.
- **Longest answer (seconds)** (120): an answer still being written after this long stops where it is.

### Plugin models {#plugin-compute}

The language model plugins ask, and how much of the home's models each plugin may use (for plugins that ask for the compute capabilities).

- **Model server for plugins (Ollama)** and **Model for plugins** (empty): the tag check's server and model. The server must be this home or a machine on the local network: a server on the internet is refused, and the plugin is told so.
- **Questions a day per plugin** (2,000) and **Texts a day per plugin** (50,000): over them, the plugin is told it used its share until the next day (UTC).
- **Longest question (seconds)** (120): a longer question is ended.

Plugins ask the model one question at a time with Maktaba's own model steps, and get at most one turn in three while Maktaba's work waits. Maktaba never logs what plugins ask or what the model answers.

### Direct access {#direct}

Lets apps outside the home reach it directly over HTTPS, without Maktaba Cloud's relay, when the router allows it. Free on every plan. It needs the home linked to Maktaba Cloud, which gives the home its own certificate and checks it from outside. **Storage & discovery** shows whether the check passed, with **Check now**.

- **Let apps reach this home directly from outside, without the relay** (off): the home opens a port on the router (UPnP, NAT-PMP or PCP) every 20 minutes and serves the same pages and API over HTTPS on it.
- **Open the port on the router** (on): off, forward a port by hand on the router to this home's direct port (8444) and give it as **Public port**.
- If your internet provider shares your address with others (CGNAT), direct access isn't possible; remote access uses the relay.

### A secure name for this home {#public-name}

Gives the home a public name and a certificate every device trusts, from Maktaba Cloud, with no account, so TVs (Samsung, LG, Roku) and AirPlay can reach it on your network. Free on every plan, and on unless you turn it off. **Storage & discovery** shows the name and until when its certificate is good.

- **Get a secure name for this home from Maktaba, so TVs and AirPlay can reach it on your network** (on): the home sends Maktaba its public key and a certificate request, and nothing else: no account, library or addresses. Off, the home asks Maktaba nothing for it, and TVs that can't check the home's own code don't reach it on your network.
- Some routers block such names (DNS rebinding protection); the page says so, and apps then use the home's address.

## What the states and messages mean {#states}

- **changed**: the saved value differs from the built-in default.
- **unsaved**: you edited the value and have not saved it yet.
- **Default: …**: the built-in value that applies when you change nothing.
- **n to fix**: settings in this group hold a value that cannot be saved.
- **Saved. n rule(s) differ from the defaults.**: the save worked; n is the total in this section.
- **Saved to draft change #n**: a TV setting was saved into a TV change; it goes on the air when approved.
- **Back to the default.**: the setting now uses the built-in value.
- **Only admins can change the rules.**: you are not an admin; you can only read.

## FAQ {#faq}

### When does a change take effect? {#faq-when}

From the next time its step runs; you can see the steps and when they run on [Processing](/help/processing). TV settings go on the air through [TV changes](/help/tv-changes) while TV staging is on.

### How do I undo everything I changed in a section? {#faq-undo-all}

Unsaved edits: **Discard changes**. Saved changes: press **Back to default** on each setting marked **changed**.

### Why does the search not find a setting I know exists? {#faq-search}

The search looks only in the open tab. Open the right section first; the list of [sections](#sections) above helps.

### Will a new Maktaba version change my settings? {#faq-upgrade}

No. Your saved values stay. Settings you never changed follow the new defaults.

### Some setting names are in English. Why? {#faq-english}

Not every setting has a translation yet. The name in the app is the one this guide uses.

## When something goes wrong {#troubleshooting}

### Could not load the rules. {#load-error}

- **What it means:** the page could not read the rules from the server.
- **Does Maktaba fix it itself?** No; the page does not try again by itself.
- **What you can do:** reload the page. If it keeps failing, check [System health](/help/system-health).

### Not saved: … {#not-saved}

- **What it means:** the server refused the save; the message names the setting and the reason, and that setting is marked.
- **Does Maktaba fix it itself?** No. Nothing of that save was written.
- **What you can do:** correct the marked value and press **Save** again.

### Fix n setting(s) marked below before saving {#fix-errors}

- **What it means:** a value you typed is not allowed, for example "Enter a whole number.", "Must be at least …", "Enter a time as HH:MM" or "Enter a colour as #RRGGBB".
- **Does Maktaba fix it itself?** No. **Save** stays off until it is fixed.
- **What you can do:** correct the value, or press **Undo change** on that setting.

### The saved value cannot be used, so the default applies {#invalid-saved}

- **What it means:** a value saved earlier is no longer valid, often after an update changed what the setting accepts.
- **Does Maktaba fix it itself?** It uses the default meanwhile, so nothing breaks.
- **What you can do:** enter a valid value and save, or press **Back to default**.

### The saved rules name settings that no longer exist {#unknown-settings}

- **What it means:** a setting saved earlier was removed or renamed in a newer version.
- **Does Maktaba fix it itself?** It ignores them.
- **What you can do:** press **Remove them** to clean up.

### The preview failed {#preview-failed}

- **What it means:** **Preview channels** could not plan, or "The pipeline does not answer".
- **Does Maktaba fix it itself?** No; your saved rules are not touched.
- **What you can do:** check that processing is running on [Processing](/help/processing), then try again.
