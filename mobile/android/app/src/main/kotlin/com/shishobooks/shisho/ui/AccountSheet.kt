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
import androidx.compose.foundation.layout.fillMaxHeight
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
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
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
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.layout.AlignmentLine
import androidx.compose.ui.layout.LastBaseline
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.text
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.constrainWidth
import androidx.compose.ui.unit.dp
import androidx.core.content.FileProvider
import com.shishobooks.shisho.AddressAdded
import com.shishobooks.shisho.R
import com.shishobooks.shisho.SignInProblem
import com.shishobooks.shisho.core.Account
import com.shishobooks.shisho.core.PrimaryAction
import com.shishobooks.shisho.core.ServerAddresses
import com.shishobooks.shisho.core.syncState as readSyncState
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/**
 * The signed-in account: its Server Addresses, the versions on both sides, the last
 * sync, the app's acknowledgements, and signing out, with every other
 * account on this device to switch to at once, each with its own copy of
 * its library.
 */
@Composable
fun AccountSheet() {
    val model = LocalModel.current
    val account = model.currentAccount ?: return
    var signingOut by rememberSaveable { mutableStateOf(false) }
    var addingAddress by rememberSaveable { mutableStateOf(false) }
    // Said under the addresses until the sheet closes.
    var unreachableAdded by remember { mutableStateOf(false) }
    var diagnosing by rememberSaveable { mutableStateOf(false) }
    var pickingLook by rememberSaveable { mutableStateOf(false) }
    var acknowledging by rememberSaveable { mutableStateOf(false) }
    Sheet({ model.showingAccount = false }) { close ->
        SheetHeading(text(R.string.account)) { SmallPrimaryButton(text(R.string.done), close, Modifier.testTag("account.done")) }
        Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).sheetEnd(), horizontalAlignment = Alignment.CenterHorizontally) {
            Column(Modifier.widthIn(max = 520.dp).fillMaxWidth().padding(start = 20.dp, end = 20.dp, bottom = 24.dp), Arrangement.spacedBy(20.dp)) {
                Identity(account) { pickingLook = true }
                AccountsCard(account)
                AddressesCard(unreachableAdded) {
                    unreachableAdded = false
                    addingAddress = true
                }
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
        if (addingAddress) AddAddressSheet({ addingAddress = false }) { unreachableAdded = true }
    }
    if (signingOut) {
        // Names the account as well as its server, since several accounts can
        // be on one server.
        ConfirmDialog(text(R.string.sign_out_title, account.username, account.serverNameInText), text(R.string.sign_out), "account.signOut.confirm", { signingOut = false }) {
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
        Text(account.serverNameInText, color = Theme.mutedForeground, style = Type.subheadline)
    }
}

/**
 * Every account on this device: tapping one opens its library at once, from
 * its own copy, and syncs it. Pressing and holding one, as TalkBack's actions
 * do, makes it primary or stops it being primary. It also offers to remove a
 * signed-out one from this device, and the sheet stays open without it.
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
                var menu by remember(account.id) { mutableStateOf(false) }
                val askToRemove = { scope.launch { removal = AccountRemoval(account, model.unsentChanges(account)) } }
                val primaryChoice = when (model.primaryAction(account, primaryId, all.size)) {
                    PrimaryAction.Remove -> PrimaryChoice(removePrimaryLabel, "account.primary.remove", Lucide.StarOff) { model.setPrimaryAccount(null) }
                    PrimaryAction.Make -> PrimaryChoice(makePrimaryLabel, "account.primary.make", Lucide.Star) { model.setPrimaryAccount(account.id) }
                    null -> null
                }
                Box {
                    CardRow(
                        { if (!on) model.switchAccount(account.id) },
                        Modifier.testTag("account.switch.${account.username}").semantics {
                            selected = on
                            customActions = listOfNotNull(
                                primaryChoice?.let { choice ->
                                    CustomAccessibilityAction(choice.label) {
                                        choice.act()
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
                        onLongClick = if (signedOut || primaryChoice != null) ({ menu = true }) else null,
                    ) {
                        AccountAvatar(account, 32.dp)
                        Column(Modifier.weight(1f), Arrangement.spacedBy(2.dp)) {
                            // The badge goes under the name when they don't fit
                            // side by side, so neither breaks mid-word.
                            FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(4.dp), itemVerticalAlignment = Alignment.CenterVertically) {
                                Text(account.username, style = Type.subheadline.semibold)
                                if (isPrimary) Badge(text(R.string.primary_account))
                            }
                            OneLine(if (signedOut) text(R.string.signed_out_account, account.serverName) else account.serverName, color = Theme.mutedForeground, style = Type.footnote)
                        }
                        if (on) Icon(Lucide.Check, 18.dp, tint = Theme.primary)
                    }
                    ChoiceMenu(menu, { menu = false }) {
                        primaryChoice?.let { choice ->
                            MenuItem(
                                choice.label, choice.tag,
                                {
                                    menu = false
                                    choice.act()
                                },
                                choice.icon,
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

/** The menu's choice for an account's primary status, which TalkBack offers as an action too. */
private class PrimaryChoice(val label: String, val tag: String, val icon: Lucide, val act: () -> Unit)

/** A short mark beside an account or address, as the one the app opens each time it starts, or the address in use. */
@Composable
private fun Badge(label: String, modifier: Modifier = Modifier) {
    Text(
        label,
        modifier.background(Theme.primary.copy(alpha = 0.12f), RoundedCornerShape(4.dp)).padding(horizontal = 6.dp, vertical = 2.dp),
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
        text(R.string.remove_account_title, account.username, account.serverNameInText), text(R.string.remove_account), "account.remove.confirm", dismiss,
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

/**
 * The account's Server Addresses, in order of preference, with the one in
 * use marked: each can be moved, or removed while there's another, and more
 * added. unreachableAdded says one just added didn't answer.
 */
@Composable
private fun AddressesCard(unreachableAdded: Boolean, add: () -> Unit) {
    val model = LocalModel.current
    val addresses = model.addresses
    val inUse = model.addressShown
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(text(R.string.addresses), Modifier.padding(horizontal = 16.dp).semantics { heading() }, Theme.mutedForeground, style = Type.subheadline)
        Card(Modifier.fillMaxWidth().testTag("account.addresses")) {
            addresses.forEachIndexed { index, address ->
                AddressRow(index, address, addresses.size, address == inUse)
                Hairline()
            }
            if (inUse == null) {
                Text(
                    text(R.string.addresses_none_answering), Modifier.testTag("account.addresses.none").fillMaxWidth().padding(horizontal = 16.dp, vertical = 12.dp),
                    Theme.mutedForeground, style = Type.subheadline,
                )
                Hairline()
            }
            CardRow(add, Modifier.testTag("account.address.add"), minHeight = 48.dp) {
                Icon(Lucide.Plus, 17.dp, tint = Theme.primary)
                Text(text(R.string.add_address), color = Theme.primary, style = Type.subheadline.semibold)
            }
        }
        if (unreachableAdded) {
            Text(
                text(R.string.address_unreachable_note), Modifier.testTag("account.addresses.note").fillMaxWidth().padding(horizontal = 16.dp),
                Theme.mutedForeground, style = Type.footnote,
            )
        }
        Text(text(R.string.addresses_hint), Modifier.fillMaxWidth().padding(horizontal = 16.dp), Theme.mutedForeground, style = Type.footnote)
    }
}

/**
 * An address, then its In use badge if it has one: beside it when both fit on
 * one line, as iOS's ViewThatFits picks, and under it otherwise. Under it, the
 * badge's box gets the space a line of the address has under its baseline, so
 * a row that ends in the badge is inset as one that ends in text.
 */
@Composable
private fun AddressAndBadge(modifier: Modifier = Modifier, content: @Composable () -> Unit) {
    Layout(content, modifier) { measurables, constraints ->
        val loose = constraints.copy(minWidth = 0, minHeight = 0)
        val beside = 6.dp.roundToPx()
        val oneLine = measurables[0].maxIntrinsicWidth(constraints.maxHeight)
        val address = measurables[0].measure(loose)
        val badge = measurables.getOrNull(1)?.measure(loose)
        when {
            badge == null -> layout(constraints.constrainWidth(address.width), address.height) { address.placeRelative(0, 0) }
            oneLine + beside + badge.width <= constraints.maxWidth -> {
                val height = maxOf(address.height, badge.height)
                layout(constraints.constrainWidth(address.width + beside + badge.width), height) {
                    address.placeRelative(0, (height - address.height) / 2)
                    badge.placeRelative(address.width + beside, (height - badge.height) / 2)
                }
            }
            else -> {
                val under = address.height + 4.dp.roundToPx()
                val baseline = address[LastBaseline]
                val underBaseline = if (baseline == AlignmentLine.Unspecified) 0 else address.height - baseline
                layout(constraints.constrainWidth(maxOf(address.width, badge.width)), under + badge.height + underBaseline) {
                    address.placeRelative(0, 0)
                    badge.placeRelative(0, under)
                }
            }
        }
    }
}

/** One of the account's addresses, as it's stored, with its menu: move it up or down, or remove it unless it's the only one. */
@Composable
private fun AddressRow(index: Int, address: String, count: Int, inUse: Boolean) {
    val model = LocalModel.current
    var menu by remember(index, address) { mutableStateOf(false) }
    Row(Modifier.fillMaxWidth().heightIn(min = 48.dp).padding(start = 16.dp, end = 4.dp), Arrangement.spacedBy(8.dp), Alignment.CenterVertically) {
        // A line of the address and the 14dp above and below it come to about
        // the row's minimum height, so a wrapped address is inset as a
        // one-line one is, rather than a one-line one being centered in a
        // taller row.
        AddressAndBadge(Modifier.weight(1f).padding(vertical = 14.dp)) {
            // A long address wraps, filling its lines, rather than hiding its
            // middle.
            Text(
                ServerAddresses.breakingAnywhere(address),
                Modifier.testTag("account.address.$index").clearAndSetSemantics { text = AnnotatedString(address) },
                style = Type.subheadline,
            )
            if (inUse) Badge(text(R.string.address_in_use), Modifier.testTag("account.address.$index.inUse"))
        }
        Box {
            BarButton(Lucide.Ellipsis, text(R.string.address_options), { menu = true }, Modifier.testTag("account.address.$index.menu"))
            ChoiceMenu(menu, { menu = false }) {
                if (index > 0) {
                    MenuItem(
                        text(R.string.address_move_up), "account.address.moveUp",
                        {
                            menu = false
                            model.moveAddress(index, -1)
                        },
                        Lucide.ArrowUp,
                    )
                }
                if (index < count - 1) {
                    MenuItem(
                        text(R.string.address_move_down), "account.address.moveDown",
                        {
                            menu = false
                            model.moveAddress(index, 1)
                        },
                        Lucide.ArrowDown,
                    )
                }
                MenuItem(
                    text(R.string.remove), "account.address.remove",
                    {
                        menu = false
                        model.removeAddress(index)
                    },
                    Lucide.Trash, destructive = true, enabled = count > 1,
                )
            }
        }
    }
}

/**
 * Adds a Server Address to the account, after asking who's there: one of
 * another Shisho server is refused, and one that doesn't answer is saved,
 * which unreachable hears of.
 */
@Composable
private fun AddAddressSheet(close: () -> Unit, unreachable: () -> Unit) {
    val model = LocalModel.current
    val scope = rememberCoroutineScope()
    val resources = resources()
    var entered by rememberSaveable { mutableStateOf("") }
    var message by remember { mutableStateOf<String?>(null) }
    var adding by remember { mutableStateOf<Job?>(null) }
    val focus = remember { FocusRequester() }
    var focused by remember { mutableStateOf(false) }
    val fieldLabel = text(R.string.address)
    Sheet(close) { hide ->
        val submit = submit@{
            if (adding != null || entered.isBlank()) return@submit
            message = null
            adding = scope.launch {
                val added = model.addAddress(entered)
                if (!isActive) return@launch
                adding = null
                when (added) {
                    null, AddressAdded.Saved -> hide()
                    AddressAdded.SavedUnreachable -> {
                        unreachable()
                        hide()
                    }
                    AddressAdded.Refused -> message = resources.getString(R.string.address_refused)
                    AddressAdded.Duplicate -> message = resources.getString(R.string.address_duplicate)
                    is AddressAdded.Invalid -> message = resources.message(SignInProblem.Address(added.problem))
                }
            }
            Unit
        }
        // Laid out as sign-in is, and as iOS's is: the labeled field, any
        // problem under it, and Add below them.
        // Cancel stops an address still being asked at once, not once the
        // sheet has gone, so one that answers meanwhile isn't added.
        SheetBar(text(R.string.add_address), {
            adding?.cancel()
            hide()
        }, "address.cancel")
        // Full height, as iOS's is, so the keyboard leaves Add in view.
        Column(
            Modifier.fillMaxHeight().verticalScroll(rememberScrollState()).sheetEnd().padding(start = 20.dp, end = 20.dp, top = 8.dp, bottom = 24.dp),
            Arrangement.spacedBy(18.dp),
        ) {
            LabeledInput(fieldLabel, Lucide.Server, focused) {
                BasicTextField(
                    entered,
                    {
                        // What was being checked isn't what's there now.
                        if (it != entered) {
                            adding?.cancel()
                            adding = null
                        }
                        entered = it
                        message = null
                    },
                    Modifier.testTag("address.field").fillMaxWidth().focusRequester(focus).onFocusChanged { focused = it.isFocused }
                        .semantics { contentDescription = fieldLabel },
                    singleLine = true, textStyle = Type.body.copy(color = Theme.foreground), cursorBrush = SolidColor(Theme.primary),
                    keyboardOptions = KeyboardOptions(KeyboardCapitalization.None, autoCorrectEnabled = false, KeyboardType.Uri, ImeAction.Done),
                    keyboardActions = KeyboardActions(onDone = { submit() }),
                ) { field ->
                    Box(contentAlignment = Alignment.CenterStart) {
                        if (entered.isEmpty()) OneLine(text(R.string.server_example), color = Theme.mutedForeground, style = Type.body)
                        field()
                    }
                }
            }
            message?.let { NoticeCard(it, Lucide.TriangleAlert, Modifier.testTag("address.message"), Theme.destructive) }
            PrimaryButton({ submit() }, Modifier.testTag("address.save"), enabled = adding == null && entered.isNotBlank()) {
                Box(contentAlignment = Alignment.Center) {
                    Text(text(R.string.add), Modifier.alpha(if (adding != null) 0f else 1f))
                    if (adding != null) CircularProgressIndicator(Modifier.size(22.dp), color = Theme.primaryForeground, strokeWidth = 2.5.dp)
                }
            }
        }
        LaunchedEffect(Unit) { focus.requestFocus() }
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
