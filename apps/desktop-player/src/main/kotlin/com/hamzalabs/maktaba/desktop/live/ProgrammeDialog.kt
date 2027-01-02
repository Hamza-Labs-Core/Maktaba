package com.hamzalabs.maktaba.desktop.live

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.unit.dp
import com.hamzalabs.maktaba.core.api.LiveChannel
import com.hamzalabs.maktaba.core.api.Programme
import com.hamzalabs.maktaba.desktop.LocalTexts
import com.hamzalabs.maktaba.desktop.shell.MaktabaAlertDialog
import com.hamzalabs.maktaba.desktop.shell.Route

/**
 * A programme's details from the guide: its title, channel and time, series and description, with
 * Watch live while it is on, and its video, series and library when the home says this account
 * may open them. One above the account's limit shows its time only and leads nowhere.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun ProgrammeDialog(channel: LiveChannel, p: Programme, airing: Boolean, onDismiss: () -> Unit, onOpen: (Route) -> Unit) {
    val t = LocalTexts.current
    val leads = if (p.restricted) emptyList() else listOfNotNull(
        p.videoId?.let { Triple("video", t["live.openVideo"], Route.Video(it)) },
        p.seriesId?.let { Triple("series", t["live.openSeries"], Route.Series(it)) },
        p.libraryId?.let { Triple("library", t["live.openLibrary"], Route.Library(it)) },
    )
    MaktabaAlertDialog(
        onDismissRequest = onDismiss,
        modifier = Modifier.testTag("programme-dialog"),
        title = { Text(programmeTitle(p, t)) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                if (airing) Text(t["live.onNow"], style = MaterialTheme.typography.labelLarge)
                Text("${channel.name} · ${timeRange(p)}")
                if (!p.restricted) {
                    listOfNotNull(p.series?.takeIf { it.isNotBlank() }, p.episodeLabel).joinToString(" · ")
                        .takeIf { it.isNotEmpty() }?.let { Text(it) }
                    p.desc?.takeIf { it.isNotBlank() }?.let {
                        // a long one scrolls in its place: the buttons under it stay in view
                        Text(it, Modifier.heightIn(max = 240.dp).verticalScroll(rememberScrollState()))
                    }
                }
                if (leads.isNotEmpty()) {
                    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        for ((name, label, route) in leads) {
                            OutlinedButton(onClick = { onOpen(route) }, modifier = Modifier.testTag("programme-$name")) { Text(label) }
                        }
                    }
                }
            }
        },
        confirmButton = {
            // a programme above the account's limit offers no Watch: the home would refuse it
            if (airing && !p.restricted) {
                Button(onClick = { onOpen(Route.Channel(channel.id)) }, modifier = Modifier.testTag("programme-watch")) { Text(t["live.watchLive"]) }
            }
        },
        dismissButton = { TextButton(onClick = onDismiss, modifier = Modifier.testTag("programme-close")) { Text(t["common.close"]) } },
    )
}
