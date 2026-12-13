package com.shishobooks.shisho.ui

import android.content.ClipData
import android.content.Context
import android.content.Intent
import android.icu.text.RelativeDateTimeFormatter
import android.text.format.DateUtils
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.core.content.FileProvider
import com.shishobooks.shisho.R
import com.shishobooks.shisho.core.Account
import com.shishobooks.shisho.core.syncState as readSyncState
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/**
 * The signed-in account: which server, the versions on both sides, the last
 * sync, the app's acknowledgements, and signing out, with every other
 * account on this device to switch to at once, each with its own copy of
 * its library.
 */
@Composable
fun AccountSheet() {
    val model = LocalModel.current
    val account = model.session?.account ?: return
    var signingOut by rememberSaveable { mutableStateOf(false) }
    var diagnosing by rememberSaveable { mutableStateOf(false) }
    var pickingLook by rememberSaveable { mutableStateOf(false) }
    var acknowledging by rememberSaveable { mutableStateOf(false) }
    Sheet({ model.showingAccount = false }) { close ->
        SheetHeading(text(R.string.account)) { SmallPrimaryButton(text(R.string.done), close, Modifier.testTag("account.done")) }
        Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).sheetEnd(), horizontalAlignment = Alignment.CenterHorizontally) {
            Column(Modifier.widthIn(max = 520.dp).fillMaxWidth().padding(start = 20.dp, end = 20.dp, bottom = 24.dp), Arrangement.spacedBy(20.dp)) {
                Identity(account) { pickingLook = true }
                AccountsCard(account)
                DetailsCard(account)
                AcknowledgementsCard { acknowledging = true }
                Actions({ diagnosing = true }, { signingOut = true })
                Text(
                    text(R.string.sign_out_hint), Modifier.fillMaxWidth().padding(horizontal = 8.dp), Theme.mutedForeground,
                    style = Type.footnote, textAlign = TextAlign.Center,
                )
            }
        }
        // Over this sheet, so it's still open under them.
        if (pickingLook) LookSheet(account) { pickingLook = false }
        if (diagnosing) DiagnosticsSheet { diagnosing = false }
        if (acknowledging) AcknowledgementsSheet { acknowledging = false }
    }
    if (signingOut) {
        // Names the account as well as its server, since several accounts can
        // be on one server.
        ConfirmDialog(text(R.string.sign_out_title, account.username, account.host), text(R.string.sign_out), "account.signOut.confirm", { signingOut = false }) {
            signingOut = false
            model.showingAccount = false
            model.signOut()
        }
    }
}

private fun timeAgo(at: Long): String {
    val now = System.currentTimeMillis()
    if (now - at < DateUtils.MINUTE_IN_MILLIS) {
        return RelativeDateTimeFormatter.getInstance().format(RelativeDateTimeFormatter.Direction.PLAIN, RelativeDateTimeFormatter.AbsoluteUnit.NOW)
    }
    return DateUtils.getRelativeTimeSpanString(at, now, DateUtils.MINUTE_IN_MILLIS).toString()
}

@Composable
private fun Identity(account: Account, pickLook: () -> Unit) {
    val label = text(R.string.change_avatar)
    Column(Modifier.fillMaxWidth(), Arrangement.spacedBy(10.dp), Alignment.CenterHorizontally) {
        Box(
            Modifier
                .testTag("account.avatar")
                .pressable(text(R.string.change_avatar_hint), shape = CircleShape, onClick = pickLook)
                .semantics { contentDescription = label }
                .padding(4.dp),
        ) {
            AccountAvatar(account, 68.dp)
            Box(
                Modifier.align(Alignment.BottomEnd).offset(2.dp, 2.dp).size(26.dp).background(Theme.card, CircleShape).border(1.dp, Theme.border, CircleShape),
                Alignment.Center,
            ) { FixedIcon(Lucide.Pencil, 13.dp) }
        }
        Text(account.username, style = Type.title3.bold)
        Text(account.host, color = Theme.mutedForeground, style = Type.subheadline)
    }
}

/**
 * Every account on this device: tapping one opens its library at once, from
 * its own copy, and syncs it. Pressing and holding one, as TalkBack's actions
 * do, makes it primary or stops it being primary, and offers to remove a
 * signed-out one from this device; the sheet stays open without it.
 */
@Composable
private fun AccountsCard(current: Account) {
    val model = LocalModel.current
    val scope = rememberCoroutineScope()
    var removal by remember { mutableStateOf<AccountRemoval?>(null) }
    val removeLabel = text(R.string.remove_account)
    val makePrimaryLabel = text(R.string.make_primary)
    val removePrimaryLabel = text(R.string.remove_primary)
    val all = model.allAccounts
    val primaryId = model.primaryAccountId
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Card(Modifier.fillMaxWidth()) {
            all.forEach { account ->
                val on = account.id == current.id
                val signedOut = model.isSignedOut(account)
                val isPrimary = account.id == primaryId
                // With one account there's nothing else to open at launch.
                val canBePrimary = !isPrimary && !signedOut && all.size > 1
                var menu by remember(account.id) { mutableStateOf(false) }
                val askToRemove = { scope.launch { removal = AccountRemoval(account, model.unsentChanges(account)) } }
                val primaryAction: Pair<String, () -> Unit>? = when {
                    isPrimary -> removePrimaryLabel to { model.setPrimaryAccount(null) }
                    canBePrimary -> makePrimaryLabel to { model.setPrimaryAccount(account.id) }
                    else -> null
                }
                Box {
                    CardRow(
                        { if (!on) model.switchAccount(account.id) },
                        Modifier.testTag("account.switch.${account.username}").semantics {
                            selected = on
                            customActions = listOfNotNull(
                                primaryAction?.let { (label, act) ->
                                    CustomAccessibilityAction(label) {
                                        act()
                                        true
                                    }
                                },
                                if (signedOut) {
                                    CustomAccessibilityAction(removeLabel) {
                                        askToRemove()
                                        true
                                    }
                                } else {
                                    null
                                },
                            )
                        },
                        if (on) null else text(R.string.switch_hint),
                        onLongClick = if (signedOut || primaryAction != null) ({ menu = true }) else null,
                    ) {
                        AccountAvatar(account, 32.dp)
                        Column(Modifier.weight(1f), Arrangement.spacedBy(2.dp)) {
                            // The badge goes under the name when they don't fit
                            // side by side, so neither breaks mid-word.
                            FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(4.dp), itemVerticalAlignment = Alignment.CenterVertically) {
                                Text(account.username, style = Type.subheadline.semibold)
                                if (isPrimary) PrimaryAccountBadge()
                            }
                            OneLine(if (signedOut) text(R.string.signed_out_account, account.host) else account.host, color = Theme.mutedForeground, style = Type.footnote)
                        }
                        if (on) Icon(Lucide.Check, 18.dp, tint = Theme.primary)
                    }
                    ChoiceMenu(menu, { menu = false }) {
                        if (isPrimary) {
                            MenuItem(
                                removePrimaryLabel, "account.primary.remove",
                                {
                                    menu = false
                                    model.setPrimaryAccount(null)
                                },
                                Lucide.StarOff,
                            )
                        } else if (canBePrimary) {
                            MenuItem(
                                makePrimaryLabel, "account.primary.make",
                                {
                                    menu = false
                                    model.setPrimaryAccount(account.id)
                                },
                                Lucide.Star,
                            )
                        }
                        if (signedOut) {
                            MenuItem(
                                removeLabel, "account.remove",
                                {
                                    menu = false
                                    askToRemove()
                                },
                                Lucide.Trash, destructive = true,
                            )
                        }
                    }
                }
                Hairline()
            }
            CardRow(model::addAccount, Modifier.testTag("account.add"), minHeight = 48.dp) {
                Icon(Lucide.Plus, 17.dp, tint = Theme.primary)
                Text(text(R.string.add_server), color = Theme.primary, style = Type.subheadline.semibold)
            }
        }
        if (all.size > 1) {
            Text(text(R.string.primary_hint), Modifier.fillMaxWidth().padding(horizontal = 16.dp), Theme.mutedForeground, style = Type.footnote)
        }
    }
    removal?.let { RemoveAccountDialog(it) { removal = null } }
}

/** Marks the account the app opens each time it starts. */
@Composable
private fun PrimaryAccountBadge() {
    Text(
        text(R.string.primary_account),
        Modifier.background(Theme.primary.copy(alpha = 0.12f), RoundedCornerShape(4.dp)).padding(horizontal = 6.dp, vertical = 2.dp),
        Theme.primary, style = Type.caption2.semibold,
    )
}

/**
 * A signed-out account the user asked to remove from this device, with how
 * many changes it never sent, counted before asking, or null when they
 * couldn't be.
 */
data class AccountRemoval(val account: Account, val unsentChanges: Int?)

/**
 * Asks before removing a signed-out account from this device, naming it as
 * signing out does, and saying what goes with it.
 */
@Composable
fun RemoveAccountDialog(removal: AccountRemoval, dismiss: () -> Unit) {
    val model = LocalModel.current
    val account = removal.account
    // Changes that couldn't be counted might be there, so they're warned of too.
    val unsent = when (val count = removal.unsentChanges) {
        null -> text(R.string.remove_account_unsent_unknown)
        0 -> null
        else -> pluralStringResource(R.plurals.remove_account_unsent, count, count)
    }
    ConfirmDialog(
        text(R.string.remove_account_title, account.username, account.host), text(R.string.remove_account), "account.remove.confirm", dismiss,
        message = listOfNotNull(text(R.string.remove_account_message), unsent).joinToString(" "),
    ) {
        dismiss()
        model.removeAccount(account.id)
    }
}

@Composable
private fun DetailsCard(account: Account) {
    val model = LocalModel.current
    val sync by observed("sync") { readSyncState(it) }
    Card(Modifier.fillMaxWidth()) {
        DetailRow(text(R.string.server), account.server)
        Hairline()
        DetailRow(text(R.string.server_version), account.serverVersion)
        Hairline()
        DetailRow(text(R.string.app_version), model.installation.appVersion)
        Hairline()
        val synced = sync?.lastSyncedAt
        when {
            model.isSyncing -> DetailRow(text(R.string.last_synced), text(R.string.syncing), spins = true)
            synced == null -> DetailRow(text(R.string.last_synced), text(R.string.never))
            else -> DetailRow(text(R.string.last_synced), timeAgo(synced))
        }
    }
}

/** Opens what the app ships under licenses that ask to be passed on. */
@Composable
private fun AcknowledgementsCard(open: () -> Unit) {
    Card(Modifier.fillMaxWidth()) {
        CardRow(open, Modifier.testTag("account.acknowledgements"), minHeight = 48.dp) {
            Text(text(R.string.acknowledgements), Modifier.weight(1f), style = Type.subheadline)
            Icon(Lucide.ChevronRight, 16.dp, tint = Theme.mutedForeground)
        }
    }
}

@Composable
private fun DetailRow(label: String, value: String, spins: Boolean = false) {
    Row(
        Modifier.semantics(mergeDescendants = true) {}.fillMaxWidth().heightIn(min = 48.dp).padding(horizontal = 16.dp, vertical = 8.dp),
        Arrangement.spacedBy(12.dp), Alignment.CenterVertically,
    ) {
        Text(label, color = Theme.mutedForeground, style = Type.subheadline)
        if (spins) {
            Box(Modifier.weight(1f), Alignment.CenterEnd) {
                CircularProgressIndicator(Modifier.size(18.dp).semantics { contentDescription = value }, color = Theme.primary, strokeWidth = 2.dp)
            }
        } else {
            Text(value, Modifier.weight(1f), style = Type.subheadline, textAlign = TextAlign.End, maxLines = 1, overflow = TextOverflow.MiddleEllipsis)
        }
    }
}

@Composable
private fun Actions(diagnose: () -> Unit, signOut: () -> Unit) {
    val model = LocalModel.current
    val scope = rememberCoroutineScope()
    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
        OutlineButton(text(R.string.sync_now), Lucide.Refresh, { scope.launch { model.syncNow() } }, Modifier.testTag("account.sync"), enabled = !model.isSyncing)
        OutlineButton(text(R.string.export_diagnostics), Lucide.FileSearch, diagnose, Modifier.testTag("account.diagnostics"))
        OutlineButton(text(R.string.sign_out), Lucide.LogOut, signOut, Modifier.testTag("account.signOut"), destructive = true)
    }
}

/**
 * The diagnostics export: the device's log of syncs and errors, with server
 * addresses and credentials removed, shown in full before it's shared.
 * Titles are left out unless included.
 */
@Composable
private fun DiagnosticsSheet(dismiss: () -> Unit) {
    val model = LocalModel.current
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var includeTitles by rememberSaveable { mutableStateOf(false) }
    var exported by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(includeTitles) { exported = model.diagnosticsText(includeTitles) }
    Sheet(dismiss) { close ->
        SheetHeading(text(R.string.diagnostics)) {
            BarButton(Lucide.Share, text(R.string.share), { exported?.let { scope.launch { share(context, it) } } }, Modifier.testTag("diagnostics.share"), enabled = exported != null)
            SmallPrimaryButton(text(R.string.done), close, Modifier.testTag("diagnostics.done"))
        }
        Column(Modifier.sheetEnd().padding(start = 20.dp, end = 20.dp, bottom = 20.dp), Arrangement.spacedBy(14.dp)) {
            Card { SettingToggle(text(R.string.include_titles), text(R.string.include_titles_hint), includeTitles, { includeTitles = it }, "diagnostics.includeTitles") }
            Box(
                Modifier.testTag("diagnostics.text").weight(1f).fillMaxSize().background(Theme.card, Theme.shape).border(1.dp, Theme.border, Theme.shape)
                    .verticalScroll(rememberScrollState()).padding(12.dp),
            ) { SelectionContainer { Text(exported.orEmpty(), style = Type.caption.copy(fontFamily = Theme.geistMono)) } }
        }
    }
}

private suspend fun share(context: Context, exported: String) {
    val uri = withContext(Dispatchers.IO) {
        val file = context.cacheDir.resolve("diagnostics/Shisho Diagnostics.txt")
        file.parentFile?.mkdirs()
        file.writeText(exported)
        FileProvider.getUriForFile(context, "${context.packageName}.files", file)
    }
    val send = Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_STREAM, uri).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
    // What the share sheet previews.
    send.clipData = ClipData.newRawUri(null, uri)
    context.startActivity(Intent.createChooser(send, null))
}
