package com.shishobooks.shisho.ui

import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.unit.dp
import com.shishobooks.shisho.R
import com.shishobooks.shisho.SyncStatus
import com.shishobooks.shisho.core.ApiError
import com.shishobooks.shisho.core.FeedProgress
import com.shishobooks.shisho.core.Format
import com.shishobooks.shisho.core.journalNotes

/**
 * What the user has to know whichever tab they're on, in the iOS app's
 * order: how far a long download of the library has got, why the device's
 * copy can't be brought up to date, such as the app or the server being too
 * old, accounts signed out or replaced, and changes made on the device the
 * server refused. Each tab's first screen shows it at its top.
 */
@Composable
fun AppNotices(modifier: Modifier = Modifier) {
    val model = LocalModel.current
    val progress = model.downloadProgress
    val failed = model.syncStatus as? SyncStatus.Failed
    val ended = model.endedSignIn
    val notes = observed("journalNotes") { journalNotes(it) }.value.orEmpty()
    val replaced = model.replacedAccountNotice?.takeIf { it.accountId == model.session?.account?.id }
    if (progress == null && failed == null && ended == null && notes.isEmpty() && replaced == null) return
    Column(modifier.padding(top = 10.dp), Arrangement.spacedBy(10.dp)) {
        if (progress != null) DownloadProgressBanner(progress)
        // Being offline shows across the app, above the tabs.
        if (failed != null) {
            NoticeCard(
                resources().message(failed.error, failed.serverVersion), Lucide.TriangleAlert, Modifier.testTag("sync.banner"), Theme.destructive,
                action = if (failed.error is ApiError.AppTooOld) ({ UpdateAppLink() }) else null,
            )
        }
        // The server ended this device's sign-in to another account, and one
        // still signed in took over.
        if (ended != null) {
            val text = if (model.serverReplacedAccountId == ended.id) text(R.string.ended_sign_in_replaced, ended.serverNameInText, ended.username) else text(R.string.ended_sign_in, ended.username, ended.serverNameInText)
            NoticeCard(text, Lucide.UserX, Modifier.testTag("signedOut.notice"), Theme.primary) {
                Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    TextLink(text(R.string.sign_in), { model.switchAccount(ended.id) }, Modifier.testTag("signedOut.signIn"))
                    TextLink(text(R.string.dismiss), model::dismissEndedSignIn, Modifier.testTag("signedOut.dismiss"))
                }
            }
        }
        // Signing in found the server set up again from scratch, so the
        // account here before was removed with the changes it hadn't sent.
        if (replaced != null) {
            val count = replaced.removedChanges
            val text = if (count == null) text(R.string.replaced_account_uncounted) else pluralStringResource(R.plurals.replaced_account, count, count)
            NoticeCard(text, Lucide.MessageCircleWarning, Modifier.testTag("account.replaced"), Theme.destructive) {
                TextLink(text(R.string.dismiss), model::dismissReplacedAccountNotice, Modifier.testTag("account.replaced.dismiss"))
            }
        }
        if (notes.isNotEmpty()) {
            val text = if (notes.size == 1) text(R.string.journal_note, notes[0].reason) else pluralStringResource(R.plurals.journal_notes, notes.size, notes.size, notes.last().reason)
            NoticeCard(text, Lucide.MessageCircleWarning, Modifier.testTag("journal.notes"), Theme.destructive) {
                TextLink(text(R.string.dismiss), model::dismissJournalNotes, Modifier.testTag("journal.notes.dismiss"))
            }
        }
    }
}

/**
 * How far a download longer than a page of the feed has got, as the first
 * one after signing in is, so a library still arriving doesn't look like all
 * there is.
 */
@Composable
private fun DownloadProgressBanner(progress: FeedProgress) {
    val percent = Format.percent(progress.fraction.toDouble())
    val spoken = text(R.string.downloading_library)
    val fraction by animateFloatAsState(progress.fraction, label = "progress")
    Card(
        Modifier.testTag("sync.progress").clearAndSetSemantics {
            contentDescription = spoken
            stateDescription = percent
        },
    ) {
        Row(Modifier.padding(14.dp), Arrangement.spacedBy(12.dp)) {
            Icon(Lucide.Refresh, 19.dp, Modifier.padding(top = 1.dp), Theme.primary)
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Row(Modifier.fillMaxWidth(), Arrangement.spacedBy(8.dp)) {
                    Text(spoken, Modifier.weight(1f), style = Type.subheadline)
                    Text(percent, color = Theme.mutedForeground, style = Type.subheadline.tabular)
                }
                ProgressBar(fraction)
            }
        }
    }
}

/**
 * In place of a screen's Books while the first copy of the library
 * downloads, under the banner that says how far it has got, or with a
 * spinner until it can say.
 */
@Composable
fun FirstDownloadNotice(modifier: Modifier = Modifier) {
    if (LocalModel.current.downloadProgress == null) {
        SyncingNotice(modifier)
    } else {
        EmptyNotice(text(R.string.library_on_its_way), Lucide.Library, modifier, text(R.string.library_on_its_way_hint))
    }
}
