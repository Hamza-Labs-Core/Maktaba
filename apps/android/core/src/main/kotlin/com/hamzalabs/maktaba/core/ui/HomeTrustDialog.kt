package com.hamzalabs.maktaba.core.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import com.hamzalabs.maktaba.core.R
import com.hamzalabs.maktaba.core.session.AppSession

/**
 * Check this home's code (Epic 35 story 35.17): the app received the home's own certificate
 * authority and asks the person to compare its code with the home's Settings → This home before
 * it trusts it. [AppSession.TrustQuestion.changed]: another CA was trusted at that address (the
 * home's identity changed). Shown over every screen while the question waits.
 */
@Composable
fun HomeTrustDialog(session: AppSession) {
    val q by session.trustQuestion.collectAsState()
    val question = q ?: return
    AlertDialog(
        onDismissRequest = { session.answerTrust(false) },
        modifier = Modifier.testTag("home-trust"),
        title = { Text(stringResource(if (question.changed) R.string.trust_title_changed else R.string.trust_title)) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Text(stringResource(if (question.changed) R.string.trust_body_changed else R.string.trust_body))
                CompositionLocalProvider(LocalLayoutDirection provides LayoutDirection.Ltr) {
                    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        Text(
                            question.code,
                            modifier = Modifier.testTag("home-trust-code"),
                            style = MaterialTheme.typography.headlineSmall,
                            fontFamily = FontFamily.Monospace,
                            fontWeight = FontWeight.SemiBold,
                        )
                        Text(question.address, style = MaterialTheme.typography.bodySmall)
                    }
                }
                Text(stringResource(R.string.trust_where), style = MaterialTheme.typography.bodySmall)
            }
        },
        confirmButton = { TextButton(onClick = { session.answerTrust(true) }) { Text(stringResource(R.string.trust_matches)) } },
        dismissButton = { TextButton(onClick = { session.answerTrust(false) }) { Text(stringResource(R.string.cancel)) } },
    )
}
