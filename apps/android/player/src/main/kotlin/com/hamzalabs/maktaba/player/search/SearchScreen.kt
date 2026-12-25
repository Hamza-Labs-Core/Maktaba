package com.hamzalabs.maktaba.player.search

import com.hamzalabs.maktaba.core.search.SearchModel
import com.hamzalabs.maktaba.core.search.SearchAnswer
import com.hamzalabs.maktaba.core.search.SUGGEST_DELAY_MS
import com.hamzalabs.maktaba.core.search.SearchTab
import androidx.compose.material.icons.outlined.AutoAwesome
import androidx.compose.material3.PrimaryTabRow
import androidx.compose.material3.Tab
import androidx.compose.runtime.DisposableEffect
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.PlayArrow
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.History
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ListItem
import androidx.compose.material3.ListItemDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.SearchBar
import androidx.compose.material3.SearchBarDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDirection
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import com.hamzalabs.maktaba.core.api.ApiClient
import com.hamzalabs.maktaba.core.api.Feature
import com.hamzalabs.maktaba.core.api.Passage
import com.hamzalabs.maktaba.core.api.RecentSearch
import com.hamzalabs.maktaba.core.api.TitleHit
import com.hamzalabs.maktaba.core.api.TranscriptHit
import com.hamzalabs.maktaba.core.layout.HingeSplit
import com.hamzalabs.maktaba.core.layout.Panes
import com.hamzalabs.maktaba.core.layout.currentPanes
import com.hamzalabs.maktaba.core.ui.ErrorState
import com.hamzalabs.maktaba.core.ui.MaktabaTokens
import com.hamzalabs.maktaba.core.ui.Message
import com.hamzalabs.maktaba.core.ui.formatDuration
import com.hamzalabs.maktaba.player.R
import com.hamzalabs.maktaba.player.shell.LocalPlayerHome
import com.hamzalabs.maktaba.player.shell.OnReselect
import com.hamzalabs.maktaba.player.shell.PlayerNavigator
import com.hamzalabs.maktaba.player.shell.Route
import com.hamzalabs.maktaba.player.shell.features
import com.hamzalabs.maktaba.core.R as CoreR
import com.hamzalabs.maktaba.core.ui.isolated
import com.hamzalabs.maktaba.player.ui.components.HomePicture
import com.hamzalabs.maktaba.player.ui.components.MissingPosterMark
import com.hamzalabs.maktaba.player.ui.components.POSTER_ASPECT
import com.hamzalabs.maktaba.player.ui.components.PosterSize
import com.hamzalabs.maktaba.player.ui.components.posterUrl
import com.hamzalabs.maktaba.player.video.VideoScreen
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/** The widest the results grow on a tablet: a readable column, centred. */
private val ResultsMaxWidth = 840.dp

/** A result's poster width in its row. */
private val ThumbWidth = 128.dp

/**
 * Search (FR-19, FR-20): Material's search bar with suggestions as you type and your recent
 * searches; submit asks the home (`POST /api/search`, hybrid) and shows **Titles** and **In the
 * transcript**. A title opens the video's page; a transcript passage opens the player at its time.
 * The state is kept by the signed-in home, so another section and back finds the same results.
 */
@Composable
fun SearchScreen(nav: PlayerNavigator) {
    val home = LocalPlayerHome.current
    val model = home.keep("search") {
        SearchModel(home.client, home.session::signedOut).apply { meaningOn = { home.capabilities.value.isOn(Feature.SEMANTIC_SEARCH) } }
    }
    SearchContent(model, home.client, nav, wordsOnly = home.features().explains(Feature.SEMANTIC_SEARCH))
}

/**
 * Search with [q] run at once, pushed on the current section's stack (a plugin panel's chip,
 * story 54.20 §2: "tappable chips that run a Maktaba search for their text").
 */
@Composable
fun SearchForScreen(q: String, nav: PlayerNavigator) {
    val home = LocalPlayerHome.current
    val model = home.keep("search.for.$q") {
        SearchModel(home.client, home.session::signedOut).apply {
            meaningOn = { home.capabilities.value.isOn(Feature.SEMANTIC_SEARCH) }
            query = q
        }
    }
    LaunchedEffect(model) { if (model.query == q) model.submit(q) }
    SearchContent(model, home.client, nav, wordsOnly = home.features().explains(Feature.SEMANTIC_SEARCH))
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun SearchContent(model: SearchModel, client: ApiClient, nav: PlayerNavigator, wordsOnly: Boolean = false) {
    var expanded by rememberSaveable { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    OnReselect(nav) { expanded = false }
    LaunchedEffect(Unit) { model.loadRecent() }
    // suggestions follow the typing once it rests, only while the field is open
    LaunchedEffect(model.query, expanded) {
        if (expanded) {
            delay(SUGGEST_DELAY_MS)
            model.suggest(model.query)
        }
    }
    val submit: (String) -> Unit = { q ->
        if (q.isNotBlank()) {
            expanded = false
            scope.launch { model.submit(q) }
        }
    }
    // a recent search runs with the order and filters on screen, as did-you-mean does
    val again: (String) -> Unit = { q ->
        if (q.isNotBlank()) {
            expanded = false
            scope.launch { model.submit(q, keepFilters = true) }
        }
    }
    val play: (String, Passage) -> Unit = { id, p -> nav.open(Route.Watch(id, p.startSec.toInt())) }
    // AI mode asks only on its tab (story 49.14): opening it asks the search's words, once, and
    // leaving it (or Search) stops the answer still coming
    LaunchedEffect(model.tab, model.submitted) {
        if (model.tab == SearchTab.Ai) model.ai.open(scope, model.submitted ?: model.query, model.choice.filters())
    }
    DisposableEffect(model.tab) { onDispose { model.ai.stop() } }

    // held like a book: the field and the results on the start page, the chosen video's page on
    // the other (a passage still plays at once); otherwise a result opens its page on the stack
    val panes = currentPanes()
    if (panes is Panes.Book) {
        val shown = model.chosen ?: model.answer?.first
        HingeSplit(
            panes,
            first = {
                SearchPane(model, client, expanded, { expanded = it }, submit, again, scope, openVideo = { model.chosen = it }, play = play, selected = shown, wordsOnly = wordsOnly)
            },
            second = { Box(Modifier.fillMaxSize().testTag("search-preview")) { Preview(shown, nav) } },
        )
    } else {
        SearchPane(model, client, expanded, { expanded = it }, submit, again, scope, openVideo = { nav.open(Route.Video(it)) }, play = play, selected = null, wordsOnly = wordsOnly)
    }
}

/** The page beside the results: the shown video's page, or what to do while there is none. */
@Composable
private fun Preview(videoId: String?, nav: PlayerNavigator) {
    if (videoId == null) {
        Message(stringResource(R.string.search_preview_hint), Modifier.testTag("search-preview-hint"))
    } else {
        key(videoId) { VideoScreen(videoId, nav) }
    }
}

/** The search bar and, under it, the recent searches or the results; [selected] is marked (the page beside them shows it). */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun SearchPane(
    model: SearchModel,
    client: ApiClient,
    expanded: Boolean,
    onExpandedChange: (Boolean) -> Unit,
    submit: (String) -> Unit,
    again: (String) -> Unit,
    scope: CoroutineScope,
    openVideo: (String) -> Unit,
    play: (String, Passage) -> Unit,
    selected: String?,
    wordsOnly: Boolean = false,
) {
    Column(Modifier.fillMaxSize().testTag("search"), horizontalAlignment = Alignment.CenterHorizontally) {
        SearchBar(
            inputField = {
                SearchBarDefaults.InputField(
                    query = model.query,
                    onQueryChange = { model.query = it },
                    onSearch = submit,
                    expanded = expanded,
                    onExpandedChange = onExpandedChange,
                    modifier = Modifier.testTag("search-field"),
                    placeholder = { Text(stringResource(R.string.search_field_hint), maxLines = 1, overflow = TextOverflow.Ellipsis) },
                    leadingIcon = { Icon(Icons.Outlined.Search, contentDescription = null) },
                    trailingIcon = if (model.query.isNotEmpty()) {
                        {
                            IconButton(onClick = { model.query = "" }) {
                                Icon(Icons.Outlined.Close, stringResource(R.string.search_clear_query))
                            }
                        }
                    } else {
                        null
                    },
                )
            },
            expanded = expanded,
            onExpandedChange = onExpandedChange,
        ) {
            LazyColumn(Modifier.fillMaxWidth().testTag("search-suggestions")) {
                if (model.query.isNotBlank()) {
                    itemsIndexed(model.suggestions, key = { i, s -> "s-$i-${s.kindWire}-${s.text}" }) { _, s ->
                        // a title opens its video; an earlier search, a word or a speaker is searched
                        SuggestionRow(s) {
                            val video = s.opensVideo
                            if (video != null) {
                                onExpandedChange(false)
                                openVideo(video)
                            } else {
                                submit(s.text)
                            }
                        }
                    }
                } else {
                    recentItems(model, again, onForget = { scope.launch { model.forget(it) } }, onClear = { scope.launch { model.clearRecent() } })
                }
            }
        }
        // search by meaning off on the home (story 51.11): an admin reads why under the box
        if (wordsOnly && !expanded) {
            Text(
                stringResource(CoreR.string.search_words_only),
                Modifier.widthIn(max = ResultsMaxWidth).fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp).testTag("search-words-only"),
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        if (!expanded) {
            SearchTabs(model)
        }
        if (!expanded && model.tab == SearchTab.Ai) {
            val uri = LocalUriHandler.current
            AiPane(
                model,
                scope,
                play = { id, at -> play(id, Passage(startSec = at)) },
                openHelp = { path -> runCatching { uri.openUri(client.home.toString().trimEnd('/') + path) } },
                modifier = Modifier.widthIn(max = ResultsMaxWidth),
            )
        } else if (!expanded) {
            Column(Modifier.widthIn(max = ResultsMaxWidth).fillMaxSize()) {
              val answer = model.answer
              val problem = model.problem
              val fresh = model.searching && (answer == null || answer.q != model.submitted?.trim())
              // the order, the filters and did-you-mean above the results, and above none found
              // (a filter that left nothing can be taken off there)
              if (answer != null && problem == null && !fresh) {
                  RefineBar(
                      model,
                      answer,
                      onSort = { scope.launch { model.sortBy(it) } },
                      onToggle = { f, b -> scope.launch { model.toggle(f, b) } },
                      onRemove = { f, v -> scope.launch { model.remove(f, v) } },
                      onClear = { scope.launch { model.clearFilters() } },
                      onDidYouMean = { scope.launch { model.acceptDidYouMean() } },
                  )
              }
              Box(Modifier.weight(1f).fillMaxWidth()) {
                when {
                    fresh ->
                        Box(Modifier.fillMaxSize().testTag("search-loading"), contentAlignment = Alignment.Center) { CircularProgressIndicator() }
                    problem != null -> ErrorState(problem, title = stringResource(R.string.search_failed), onRetry = { scope.launch { model.retry() } })
                    answer == null -> LazyColumn(Modifier.fillMaxSize()) {
                        if (model.recent.isEmpty()) {
                            item { Message(stringResource(R.string.search_empty_hint), Modifier.padding(top = 48.dp)) }
                        } else {
                            recentItems(model, again, onForget = { scope.launch { model.forget(it) } }, onClear = { scope.launch { model.clearRecent() } })
                        }
                    }
                    answer.isEmpty -> Message(stringResource(R.string.search_no_results, answer.q), Modifier.testTag("search-none"))
                    else -> Results(
                        answer,
                        client,
                        paging = model.paging,
                        selected = selected,
                        openVideo = openVideo,
                        play = play,
                        moreTitles = { scope.launch { model.moreTitles() } },
                        moreTranscripts = { scope.launch { model.moreTranscripts() } },
                    )
                }
              }
            }
        }
    }
}

/** Results and AI mode (story 49.14): Results is the default; AI mode asks only once opened. */
@Composable
private fun SearchTabs(model: SearchModel) {
    PrimaryTabRow(
        selectedTabIndex = model.tab.ordinal,
        modifier = Modifier.widthIn(max = ResultsMaxWidth).fillMaxWidth().testTag("search-tabs"),
    ) {
        Tab(
            selected = model.tab == SearchTab.Results,
            onClick = { model.tab = SearchTab.Results },
            text = { Text(stringResource(CoreR.string.search_tab_results)) },
            modifier = Modifier.testTag("tab-results"),
        )
        Tab(
            selected = model.tab == SearchTab.Ai,
            onClick = { model.tab = SearchTab.Ai },
            text = { Text(stringResource(CoreR.string.search_tab_ai)) },
            icon = { Icon(Icons.Outlined.AutoAwesome, contentDescription = null, Modifier.size(18.dp)) },
            modifier = Modifier.testTag("tab-ai"),
        )
    }
}

/** The recent searches under a header with Clear all; a tap runs one again, ✕ forgets it. */
private fun LazyListScope.recentItems(
    model: SearchModel,
    submit: (String) -> Unit,
    onForget: (RecentSearch) -> Unit,
    onClear: () -> Unit,
) {
    if (model.recent.isEmpty()) return
    item(key = "recent-header") {
        Row(
            Modifier.fillMaxWidth().padding(start = 16.dp, end = 8.dp, top = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            SectionHeading(stringResource(R.string.search_recent), Modifier.weight(1f))
            TextButton(onClick = onClear, modifier = Modifier.testTag("recent-clear")) { Text(stringResource(R.string.search_recent_clear)) }
        }
    }
    items(model.recent, key = { "r-${it.searchId}" }) { r ->
        ListItem(
            headlineContent = { Text(r.q) },
            supportingContent = { Text(stringResource(R.string.search_recent_counts, r.titleCount, r.transcriptCount)) },
            leadingContent = { Icon(Icons.Outlined.History, contentDescription = null) },
            trailingContent = {
                IconButton(onClick = { onForget(r) }, modifier = Modifier.testTag("recent-remove")) {
                    Icon(Icons.Outlined.Close, stringResource(R.string.search_recent_remove, r.q))
                }
            },
            colors = ListItemDefaults.colors(containerColor = androidx.compose.ui.graphics.Color.Transparent),
            modifier = Modifier.testTag("recent").clickable { submit(r.q) },
        )
    }
}

@Composable
private fun Results(
    answer: SearchAnswer,
    client: ApiClient,
    paging: Boolean,
    selected: String?,
    openVideo: (String) -> Unit,
    play: (String, Passage) -> Unit,
    moreTitles: () -> Unit,
    moreTranscripts: () -> Unit,
) {
    LazyColumn(Modifier.fillMaxSize().testTag("search-results")) {
        if (answer.degraded) {
            item(key = "degraded") {
                Text(
                    stringResource(R.string.search_degraded),
                    Modifier.padding(horizontal = 16.dp, vertical = 8.dp),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
        if (answer.alsoSearched.isNotEmpty()) {
            // story 5.8: the keyword search also searched the query's translation
            item(key = "also-searched") {
                Text(
                    stringResource(
                        R.string.search_also_searched,
                        answer.alsoSearched.joinToString(stringResource(R.string.search_also_searched_join)),
                    ),
                    Modifier.padding(horizontal = 16.dp, vertical = 8.dp).testTag("also-searched"),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
        if (answer.titles.isNotEmpty()) {
            item(key = "titles-header") { SectionHeading(stringResource(R.string.search_group_titles), Modifier.padding(16.dp).testTag("titles-header")) }
            items(answer.titles, key = { "t-${it.videoId}" }) { hit -> TitleRow(hit, client, hit.videoId == selected) { openVideo(hit.videoId) } }
            if (answer.moreTitles) item(key = "titles-more") { MoreButton(paging, "titles-more", moreTitles) }
        }
        if (answer.transcripts.isNotEmpty()) {
            item(key = "transcripts-header") {
                if (answer.titles.isNotEmpty()) HorizontalDivider(Modifier.padding(top = 8.dp))
                SectionHeading(stringResource(R.string.search_group_transcripts), Modifier.padding(16.dp).testTag("transcripts-header"))
            }
            items(answer.transcripts, key = { "x-${it.videoId}" }) { hit ->
                TranscriptBlock(hit, client, hit.videoId == selected, open = { openVideo(hit.videoId) }, play = { play(hit.videoId, it) })
            }
            if (answer.moreTranscripts) item(key = "transcripts-more") { MoreButton(paging, "transcripts-more", moreTranscripts) }
        }
        item(key = "end") { Spacer(Modifier.size(24.dp)) }
    }
}

@Composable
private fun SectionHeading(text: String, modifier: Modifier = Modifier) {
    Text(
        text,
        modifier.semantics { heading() },
        style = MaterialTheme.typography.titleMedium,
        color = MaterialTheme.colorScheme.primary,
    )
}

@Composable
private fun MoreButton(paging: Boolean, tag: String, onClick: () -> Unit) {
    Box(Modifier.fillMaxWidth().padding(8.dp), contentAlignment = Alignment.Center) {
        if (paging) {
            CircularProgressIndicator(Modifier.size(24.dp), strokeWidth = 2.dp)
        } else {
            TextButton(onClick = onClick, modifier = Modifier.testTag(tag)) { Text(stringResource(R.string.search_show_more)) }
        }
    }
}

/** A result's poster: the small copy, the brand's colour with a film mark when it has none. */
@Composable
private fun Thumb(client: ApiClient, videoId: String) {
    val shape = RoundedCornerShape(MaktabaTokens.Radius.sm)
    HomePicture(
        posterUrl(client, videoId, PosterSize.Small),
        Modifier.width(ThumbWidth).aspectRatio(POSTER_ASPECT).clip(shape),
    ) { MissingPosterMark() }
}

/** "Films · 1:30:00": the library and the length, what there is of them. */
private fun details(library: String, durationSec: Double?): String =
    listOfNotNull(library.takeIf { it.isNotBlank() }, durationSec?.takeIf { it > 0 }?.let(::formatDuration)).joinToString(" · ")

/** A video of Titles: poster, the title with the query's words marked, its library and length. One TalkBack node. */
@Composable
private fun TitleRow(hit: TitleHit, client: ApiClient, selected: Boolean, onClick: () -> Unit) {
    val sub = details(hit.libraryName, hit.durationSec)
    val title = hit.titleSnippet.ifBlank { hit.title }
    Row(
        Modifier
            .fillMaxWidth()
            .testTag("title-${hit.videoId}")
            .chosenBackground(selected)
            .clickable(role = Role.Button, onClick = onClick)
            .clearAndSetSemantics {
                contentDescription = listOf(hit.title.ifBlank { plain(title) }, sub).filter { it.isNotBlank() }.joinToString(", ")
                role = Role.Button
                this.selected = selected
            }
            .padding(horizontal = 16.dp, vertical = 8.dp),
        horizontalArrangement = Arrangement.spacedBy(12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Thumb(client, hit.videoId)
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(marked(title), style = MaterialTheme.typography.titleSmall, maxLines = 3, overflow = TextOverflow.Ellipsis)
            if (sub.isNotEmpty()) {
                Text(sub, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
    }
}

/** A video of In the transcript: its header (opens the page), then each passage (plays from its time). */
@Composable
private fun TranscriptBlock(hit: TranscriptHit, client: ApiClient, selected: Boolean, open: () -> Unit, play: (Passage) -> Unit) {
    // a video found by its document whose lines the page could not count says no count, not "0"
    val matches = if (hit.matches > 0) stringResource(R.string.search_matches, hit.matches) else ""
    val sub = listOf(details(hit.libraryName, hit.durationSec), matches)
        .filter { it.isNotBlank() }.joinToString(" · ")
    Column(Modifier.fillMaxWidth().padding(bottom = 8.dp)) {
        Row(
            Modifier
                .fillMaxWidth()
                .testTag("transcript-${hit.videoId}")
                .chosenBackground(selected)
                .clickable(role = Role.Button, onClick = open)
                .clearAndSetSemantics {
                    contentDescription = "${hit.title}, $sub"
                    role = Role.Button
                    this.selected = selected
                }
                    .padding(horizontal = 16.dp, vertical = 8.dp),
            horizontalArrangement = Arrangement.spacedBy(12.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Thumb(client, hit.videoId)
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(hit.title, style = MaterialTheme.typography.titleSmall, maxLines = 3, overflow = TextOverflow.Ellipsis)
                Text(sub, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
        hit.passages.forEachIndexed { i, p -> PassageRow(p, Modifier.testTag("passage-${hit.videoId}-$i")) { play(p) } }
    }
}

/** The result the page beside the list shows is marked, as Libraries marks its chosen one. */
@Composable
private fun Modifier.chosenBackground(chosen: Boolean): Modifier =
    if (chosen) background(MaterialTheme.colorScheme.secondaryContainer) else this

/** A matching line: its time and the passage, the query's words marked. Tap plays from the time. */
@Composable
private fun PassageRow(p: Passage, modifier: Modifier = Modifier, onClick: () -> Unit) {
    val time = formatDuration(p.startSec)
    val spoken = stringResource(R.string.search_play_from, time) + ": " + plain(p.snippet)
    Row(
        modifier
            .fillMaxWidth()
            .clickable(role = Role.Button, onClick = onClick)
            .clearAndSetSemantics {
                contentDescription = spoken
                role = Role.Button
            }
            .padding(start = 16.dp + ThumbWidth + 12.dp, end = 16.dp, top = 6.dp, bottom = 6.dp),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalAlignment = Alignment.Top,
    ) {
        Row(
            Modifier
                .background(MaterialTheme.colorScheme.surfaceContainerHigh, RoundedCornerShape(MaktabaTokens.Radius.sm))
                .padding(horizontal = 6.dp, vertical = 2.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Icon(Icons.Filled.PlayArrow, contentDescription = null, Modifier.size(14.dp), tint = MaterialTheme.colorScheme.primary)
            // a time reads left to right in Arabic too
            Text(time, style = MaterialTheme.typography.labelMedium.copy(textDirection = TextDirection.Ltr), color = MaterialTheme.colorScheme.primary)
        }
        Text(marked(isolated(p.snippet)), Modifier.weight(1f), style = MaterialTheme.typography.bodyMedium, maxLines = 3, overflow = TextOverflow.Ellipsis)
    }
}

@Composable
private fun marked(snippet: String): AnnotatedString {
    val color = MaterialTheme.colorScheme.primary
    return remember(snippet, color) { markedText(snippet, SpanStyle(color = color, fontWeight = FontWeight.Bold)) }
}

/**
 * The home's snippet as one text: it wraps the query's words in literal `<mark>…</mark>` (and
 * nothing else), shown in [highlight]. One run for the whole snippet, so an Arabic passage keeps
 * the space between a plain word and a marked one (the web's `renderSnippet` found this).
 */
internal fun markedText(snippet: String, highlight: SpanStyle): AnnotatedString = buildAnnotatedString {
    var inMark = false
    for (part in snippet.split(MARK)) {
        when (part) {
            "<mark>" -> inMark = true
            "</mark>" -> inMark = false
            "" -> Unit
            else -> if (inMark) withStyle(highlight) { append(part) } else append(part)
        }
    }
}

/** The snippet's words without the marks (what TalkBack reads). */
internal fun plain(snippet: String): String = snippet.replace("<mark>", "").replace("</mark>", "")

// splits keeping the tags as their own parts
private val MARK = Regex("(?=<mark>)|(?<=<mark>)|(?=</mark>)|(?<=</mark>)")
