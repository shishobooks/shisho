package com.shishobooks.shisho.ui

import android.content.Context
import android.graphics.drawable.GradientDrawable
import android.text.InputType
import android.util.TypedValue
import android.view.KeyEvent
import android.view.View
import android.view.accessibility.AccessibilityNodeInfo
import android.view.autofill.AutofillManager
import android.text.method.PasswordTransformationMethod
import android.view.inputmethod.EditorInfo
import android.view.inputmethod.InputMethodManager
import android.widget.EditText
import androidx.activity.compose.BackHandler
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.tween
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.animation.slideInHorizontally
import androidx.compose.animation.slideOutHorizontally
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.relocation.BringIntoViewRequester
import androidx.compose.foundation.relocation.bringIntoViewRequester
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CenterAlignedTopAppBar
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.graphics.RadialGradientShader
import androidx.compose.ui.graphics.ShaderBrush
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.style.BaselineShift
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.em
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.content.res.ResourcesCompat
import androidx.core.graphics.ColorUtils
import androidx.core.widget.doAfterTextChanged
import com.shishobooks.shisho.AddressOffer
import com.shishobooks.shisho.R
import com.shishobooks.shisho.SignInProblem
import com.shishobooks.shisho.core.Account
import com.shishobooks.shisho.core.ApiError
import kotlinx.coroutines.launch

private enum class Field { Server, Username, Password, NewPassword, Confirmation }

/** Signs in to a server, or with adding, to another one beside those signed in to. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SignInScreen(adding: Boolean = false) {
    val model = LocalModel.current
    val signedOut = model.signedOutAccount.takeIf { !adding }
    var server by rememberSaveable(signedOut?.id) { mutableStateOf(signedOut?.server.orEmpty()) }
    var username by rememberSaveable(signedOut?.id) { mutableStateOf(signedOut?.username.orEmpty()) }
    // Never in saved state, which Android keeps on disk.
    var password by remember(signedOut?.id) { mutableStateOf("") }
    // The password is a temporary one, so the form asks for a new one
    // instead (PasswordReset).
    val choosingNewPassword = model.choosingNewPassword
    var newPassword by remember(signedOut?.id) { mutableStateOf("") }
    var confirmation by remember(signedOut?.id) { mutableStateOf("") }
    val busy = model.signingIn
    val problem = model.signInProblem
    var focused by remember { mutableStateOf<Field?>(null) }
    val requesters = remember { Field.entries.associateWith { FocusRequester() } }
    val views = remember { mutableMapOf<Field, EditText>() }
    val focus = LocalFocusManager.current
    val haptics = LocalHapticFeedback.current
    // Read when called, not when composed: the password field's Return can
    // hold a submit from an earlier composition.
    // On the new password page the sign-in is the model's pending one,
    // whatever the sign-in form's fields hold.
    fun canSubmit() = !model.signingIn &&
        if (model.choosingNewPassword) {
            newPassword.isNotEmpty() && confirmation.isNotEmpty()
        } else {
            server.isNotEmpty() && username.isNotEmpty() && password.isNotEmpty()
        }
    val scope = rememberCoroutineScope()
    // A focused EditText that leaves leaves the keyboard up, over the
    // screen that replaces this one once signed in.
    val host = LocalView.current
    // The model's count of sign-ins when this screen's went in, kept as the
    // phone turns.
    val submittedAt = rememberSaveable { mutableIntStateOf(-1) }
    // This screen's sign-in went in, and the screen is on its way out.
    fun signedIn() = submittedAt.intValue >= 0 && model.signIns > submittedAt.intValue
    DisposableEffect(host) {
        onDispose {
            host.context.getSystemService(InputMethodManager::class.java)?.hideSoftInputFromWindow(host.windowToken, 0)
            // Signed in: autofill hears the form went in, so a password
            // manager offers to save it, which it otherwise waits for the
            // activity to finish to do.
            if (signedIn()) {
                host.context.getSystemService(AutofillManager::class.java)?.commit()
            }
        }
    }
    var removal by remember { mutableStateOf<AccountRemoval?>(null) }

    fun submit() {
        if (!canSubmit()) return
        submittedAt.intValue = model.signIns
        if (model.choosingNewPassword) {
            model.replaceTemporaryPassword(newPassword, confirmation)
        } else {
            model.signIn(server, username, password)
        }
    }

    // Leaves the new password page for the sign-in form, to fix the server
    // or username, or sign in as someone else: the temporary password is
    // typed again. Not once the new password has gone, as the sign-in it
    // finishes can't be left half done.
    var leftNewPassword by remember { mutableStateOf(false) }
    fun backToSignIn() {
        if (model.signingIn) return
        model.leaveNewPassword()
        password = ""
        leftNewPassword = true
    }

    // The system's back from the new password page is its bar's Back.
    BackHandler(enabled = choosingNewPassword, onBack = ::backToSignIn)

    // Asked for a new password, the screen moves on to its page; back from
    // it, to the password, once that field is on the form again.
    LaunchedEffect(choosingNewPassword) {
        if (choosingNewPassword) {
            // Emptied as the form goes, or autofill takes it going for a
            // sign-in and offers to save the temporary password. It's typed
            // again on coming back.
            password = ""
            requesters.getValue(Field.NewPassword).requestFocus()
        } else {
            // However else the page ended, as when Add Server goes back to
            // its form for an account signed out underneath it, what was
            // typed on it goes, so another account's page starts empty.
            // Not once signed in: autofill commits as the screen goes, and
            // saves the new password only if the fields still hold it.
            if (!signedIn()) {
                newPassword = ""
                confirmation = ""
            }
            if (leftNewPassword) {
                leftNewPassword = false
                requesters.getValue(Field.Password).requestFocus()
            }
        }
    }

    // Once for each, not again when the phone turns.
    var felt by remember { mutableStateOf(problem) }
    LaunchedEffect(problem) {
        if (problem != null && problem !== felt) haptics.performHapticFeedback(HapticFeedbackType.Reject)
        felt = problem
    }

    // The new password page slides in over the form, and back out, as a page
    // pushed onto a stack does.
    AnimatedContent(
        choosingNewPassword, Modifier.fillMaxSize().background(Theme.background).background(glow()),
        transitionSpec = {
            if (targetState) {
                slideInHorizontally(pageSlide) { it / 4 } + fadeIn(tween(220)) togetherWith slideOutHorizontally(pageSlide) { -it / 8 } + fadeOut(tween(160))
            } else {
                slideInHorizontally(pageSlide) { -it / 8 } + fadeIn(tween(220)) togetherWith slideOutHorizontally(pageSlide) { it / 4 } + fadeOut(tween(160))
            }
        },
        label = "page",
    ) { newPasswordPage ->
        // The fields on the page this draws, in order, for the keyboard bar. It
        // differs from the model's choosingNewPassword while a page slides out.
        val fields = if (newPasswordPage) listOf(Field.NewPassword, Field.Confirmation) else listOf(Field.Server, Field.Username, Field.Password)
        Column(Modifier.fillMaxSize()) {
            if (newPasswordPage) {
                CenterAlignedTopAppBar(
                    title = {},
                    // Gone while the new password is sent, as on iOS: the
                    // sign-in it finishes can't be left half done.
                    navigationIcon = { if (!busy) BarButton(Lucide.ChevronLeft, text(R.string.back), ::backToSignIn, Modifier.testTag("signin.back")) },
                    windowInsets = topBarInsets(),
                    colors = TopAppBarDefaults.topAppBarColors(containerColor = Color.Transparent),
                )
            } else if (adding) {
                CenterAlignedTopAppBar(
                    title = { Text(text(R.string.add_server), style = Type.headline.semibold) },
                    navigationIcon = { BarButton(Lucide.X, text(R.string.cancel), model::closeAddAccount, Modifier.testTag("signin.cancel")) },
                    windowInsets = topBarInsets(),
                    colors = TopAppBarDefaults.topAppBarColors(containerColor = Color.Transparent),
                )
            }
            val underBar = adding || newPasswordPage
            val insets = WindowInsets.safeDrawing.only(if (underBar) WindowInsetsSides.Horizontal + WindowInsetsSides.Bottom else WindowInsetsSides.Horizontal + WindowInsetsSides.Vertical)
            // Centered, except on a phone's page under a bar.
            val centered = Theme.tablet || !underBar
            Column(Modifier.weight(1f).windowInsetsPadding(insets)) {
                BoxWithConstraints(Modifier.weight(1f)) {
                    val height = maxHeight
                    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()), horizontalAlignment = Alignment.CenterHorizontally) {
                        Column(
                            Modifier
                                .widthIn(max = 460.dp)
                                .then(if (centered) Modifier.heightIn(min = height) else Modifier)
                                .padding(horizontal = 24.dp)
                                .padding(top = if (underBar) 8.dp else 64.dp, bottom = if (underBar) 32.dp else 24.dp),
                            Arrangement.spacedBy(26.dp, if (centered) Alignment.CenterVertically else Alignment.Top),
                            Alignment.CenterHorizontally,
                        ) {
                            if (newPasswordPage) {
                                PasswordResetHeading(model.newPasswordUsername ?: username)
                            } else if (adding) {
                                Text(text(R.string.add_server_hint), color = Theme.mutedForeground, style = Type.subheadline, textAlign = TextAlign.Center)
                            } else {
                                Brand()
                                // Kept with an error under the form, so the account can still
                                // be removed when signing in to it fails.
                                if (signedOut != null) {
                                    // Or the account goes from this device, as from the Account sheet.
                                    val remove: @Composable () -> Unit = {
                                        RemoveLink(enabled = !busy) { scope.launch { removal = AccountRemoval(signedOut, model.unsentChanges(signedOut)) } }
                                    }
                                    if (model.serverReplacedAccountId == signedOut.id) {
                                        NoticeCard(
                                            text(R.string.server_replaced_notice, signedOut.serverNameInText, signedOut.username), Lucide.Server,
                                            Modifier.testTag("signin.serverReplaced"), Theme.primary, remove,
                                        )
                                    } else {
                                        NoticeCard(
                                            text(R.string.signed_out_notice, signedOut.username, signedOut.serverNameInText), Lucide.UserX,
                                            Modifier.testTag("signin.signedOut"), Theme.primary, remove,
                                        )
                                    }
                                }
                            }
                            fun focusOf(field: Field): (Boolean) -> Unit = { has -> if (has) focused = field else if (focused == field) focused = null }
                            if (newPasswordPage) {
                                Column(verticalArrangement = Arrangement.spacedBy(16.dp)) {
                                    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                        Input(
                                            Field.NewPassword, text(R.string.new_password), Lucide.Lock, newPassword, { newPassword = it }, "signin.newPassword",
                                            requesters.getValue(Field.NewPassword), focused == Field.NewPassword, focusOf(Field.NewPassword),
                                            placeholder = text(R.string.new_password_placeholder), made = { views[Field.NewPassword] = it },
                                        ) { requesters.getValue(Field.Confirmation).requestFocus() }
                                        Text(text(R.string.new_password_hint), color = Theme.mutedForeground, style = Type.footnote)
                                    }
                                    Input(
                                        Field.Confirmation, text(R.string.confirm_new_password), Lucide.Lock, confirmation, { confirmation = it }, "signin.confirmPassword",
                                        requesters.getValue(Field.Confirmation), focused == Field.Confirmation, focusOf(Field.Confirmation),
                                        placeholder = text(R.string.confirm_new_password_placeholder), made = { views[Field.Confirmation] = it }, onNext = ::submit,
                                    )
                                }
                            } else Column(verticalArrangement = Arrangement.spacedBy(16.dp)) {
                                Input(
                                    Field.Server, text(R.string.server), Lucide.Server, server, { server = it }, "signin.server",
                                    requesters.getValue(Field.Server), focused == Field.Server, focusOf(Field.Server),
                                    spoken = text(R.string.server_address), placeholder = text(R.string.server_example), made = { views[Field.Server] = it },
                                ) { requesters.getValue(Field.Username).requestFocus() }
                                Input(
                                    Field.Username, text(R.string.username), Lucide.User, username, { username = it }, "signin.username",
                                    requesters.getValue(Field.Username), focused == Field.Username, focusOf(Field.Username),
                                    placeholder = text(R.string.username), made = { views[Field.Username] = it },
                                ) { requesters.getValue(Field.Password).requestFocus() }
                                Input(
                                    Field.Password, text(R.string.password), Lucide.Lock, password, { password = it }, "signin.password",
                                    requesters.getValue(Field.Password), focused == Field.Password, focusOf(Field.Password),
                                    placeholder = text(R.string.password), made = { views[Field.Password] = it }, onNext = ::submit,
                                )
                            }
                            var last by remember { mutableStateOf<SignInProblem?>(null) }
                            if (problem != null) last = problem
                            AnimatedVisibility(problem != null, enter = fadeIn() + expandVertically(), exit = fadeOut() + shrinkVertically()) {
                                val shown = last ?: return@AnimatedVisibility
                                val appTooOld = shown is SignInProblem.Refused && shown.error is ApiError.AppTooOld
                                NoticeCard(
                                    resources().message(shown), Lucide.TriangleAlert, Modifier.testTag("signin.error"), Theme.destructive,
                                    action = if (appTooOld) ({ UpdateAppLink() }) else null,
                                )
                            }
                            Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(14.dp)) {
                                PrimaryButton(::submit, Modifier.testTag(if (newPasswordPage) "signin.changePassword" else "signin.submit"), enabled = canSubmit()) {
                                    if (busy) {
                                        val signingIn = text(if (newPasswordPage) R.string.changing_password else R.string.signing_in)
                                        CircularProgressIndicator(
                                            Modifier.size(22.dp).semantics { contentDescription = signingIn }, color = Theme.primaryForeground, strokeWidth = 2.5.dp,
                                        )
                                    } else {
                                        Text(text(if (newPasswordPage) R.string.change_password else R.string.sign_in))
                                    }
                                }
                                if (!newPasswordPage) {
                                    Text(text(R.string.sign_in_hint), color = Theme.mutedForeground, style = Type.footnote, textAlign = TextAlign.Center)
                                }
                            }
                            // Not while a sign-in is under way, whose answer would
                            // open its account over the one picked.
                            if (!adding && !newPasswordPage) {
                                OtherAccounts(enabled = !busy) { account ->
                                    scope.launch { removal = AccountRemoval(account, model.unsentChanges(account)) }
                                }
                            }
                        }
                    }
                }
                removal?.let { RemoveAccountDialog(it) { removal = null } }
                model.addressOffer?.let { offer ->
                    AddressOfferDialog(offer) {
                        model.dismissAddressOffer()
                        submittedAt.intValue = model.signIns
                        model.signIn(server, username, password, offersAddress = false)
                    }
                }
                if (focused != null) {
                    KeyboardBar(
                        first = focused == fields.first(), last = focused == fields.last(),
                        move = { step -> focused?.let { fields.getOrNull(fields.indexOf(it) + step) }?.let { requesters.getValue(it).requestFocus() } },
                        done = {
                            views.values.firstOrNull { it.hasFocus() }?.let { field ->
                                field.context.getSystemService(InputMethodManager::class.java)?.hideSoftInputFromWindow(field.windowToken, 0)
                                field.clearFocus()
                            }
                            focus.clearFocus()
                        },
                    )
                }
            }
        }
    }
}

/**
 * Asks, before signing in, whether to add the address to the account already
 * on this device for the same user on the same server, rather than making a
 * second account. separately signs in as asked, making one.
 */
@Composable
private fun AddressOfferDialog(offer: AddressOffer, separately: () -> Unit) {
    val model = LocalModel.current
    val account = offer.account
    AlertDialog(
        model::dismissAddressOffer,
        modifier = Modifier.testIds(),
        title = { Text(text(R.string.add_address_offer_title, account.username, account.serverNameInText), style = Type.title3.semibold) },
        text = { Text(text(R.string.add_address_offer_message, account.username), style = Type.subheadline, color = Theme.mutedForeground) },
        confirmButton = {
            TextButton(model::acceptAddressOffer, Modifier.testTag("signin.addAddress.confirm")) {
                Text(text(R.string.add_address), color = Theme.primary, style = Type.subheadline.semibold)
            }
        },
        dismissButton = {
            // Wraps at large text sizes, where three buttons don't fit a line.
            FlowRow(horizontalArrangement = Arrangement.End) {
                TextButton(model::dismissAddressOffer, Modifier.testTag("signin.addAddress.cancel")) {
                    Text(text(R.string.cancel), color = Theme.foreground, style = Type.subheadline.medium)
                }
                TextButton(separately, Modifier.testTag("signin.addAddress.separate")) {
                    Text(text(R.string.sign_in_separately), color = Theme.foreground, style = Type.subheadline.medium)
                }
            }
        },
        shape = Theme.cardShape, containerColor = Theme.card, titleContentColor = Theme.foreground, tonalElevation = 0.dp,
    )
}

/** Removes the signed-out account from this device, dimmed while a sign-in is under way. */
@Composable
private fun RemoveLink(enabled: Boolean, onClick: () -> Unit) {
    Row(
        Modifier
            .testTag("signin.remove")
            .clip(Theme.shape)
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick)
            .heightIn(min = 44.dp)
            .padding(horizontal = 4.dp)
            .alpha(if (enabled) 1f else 0.5f),
        Arrangement.spacedBy(6.dp), Alignment.CenterVertically,
    ) {
        Icon(Lucide.Trash, 16.dp, tint = Theme.destructive)
        Text(text(R.string.remove_account), color = Theme.destructive, style = Type.subheadline.semibold)
    }
}

/** Moves between the fields, and puts the keyboard away, above it. */
@Composable
private fun KeyboardBar(first: Boolean, last: Boolean, move: (Int) -> Unit, done: () -> Unit) {
    Column(Modifier.background(Theme.card)) {
        Hairline()
        Row(Modifier.fillMaxWidth().padding(horizontal = 4.dp), verticalAlignment = Alignment.CenterVertically) {
            BarButton(Lucide.ChevronUp, text(R.string.previous_field), { move(-1) }, Modifier.testTag("keyboard.previous"), enabled = !first)
            BarButton(Lucide.ChevronDown, text(R.string.next_field), { move(1) }, Modifier.testTag("keyboard.next"), enabled = !last)
            Spacer(Modifier.weight(1f))
            TextLink(text(R.string.done), done, Modifier.testTag("keyboard.done").padding(end = 8.dp))
        }
    }
}

/** A labeled text field in the web app's input style, with an icon. */
@Composable
private fun Input(
    field: Field, label: String, icon: Lucide, value: String, onChange: (String) -> Unit, tag: String, requester: FocusRequester,
    focused: Boolean, onFocus: (Boolean) -> Unit, placeholder: String, spoken: String = label, made: (EditText) -> Unit,
    onNext: () -> Unit,
) {
    val outline by animateColorAsState(if (focused) Theme.primary else Theme.input, label = "outline")
    var view by remember { mutableStateOf<EditText?>(null) }
    // Scrolled into view, label and all, when it takes the focus and as the
    // keyboard comes up under it: a Compose scroll doesn't follow an
    // EditText's focus as it does a Compose field's.
    val reveal = remember { BringIntoViewRequester() }
    val keyboard = WindowInsets.ime.getBottom(LocalDensity.current)
    LaunchedEffect(focused, keyboard) {
        if (focused) reveal.bringIntoView()
    }
    Column(Modifier.bringIntoViewRequester(reveal), verticalArrangement = Arrangement.spacedBy(6.dp)) {
        // The field says its own name.
        Text(label, Modifier.clearAndSetSemantics {}, style = Type.subheadline.medium)
        Row(
            Modifier
                // The whole box takes a tap, not just the line of text in it.
                .pointerInput(Unit) { detectTapGestures { view?.focusAtEnd() } }
                .fillMaxWidth()
                .heightIn(min = 50.dp)
                .background(Theme.card, Theme.controlShape)
                .border(if (focused) 1.5.dp else 1.dp, outline, Theme.controlShape)
                .padding(horizontal = 14.dp, vertical = 8.dp),
            Arrangement.spacedBy(12.dp), Alignment.CenterVertically,
        ) {
            Icon(icon, 18.dp, tint = if (focused) Theme.primary else Theme.mutedForeground)
            Box(Modifier.weight(1f)) {
                NativeField(field, value, onChange, tag, spoken, requester, onFocus, placeholder, onNext) {
                    view = it
                    made(it)
                }
            }
        }
    }
}

/**
 * A sign-in field as an Android EditText, drawn as the app's Compose fields
 * are. Compose tells autofill a text field's kind only for a password (its
 * input type), and 1Password skips a field without one, filling the password
 * alone; a View tells it as every other app's sign-in does. All three are
 * Views, so autofill fills and highlights them alike, and the focus and keys
 * pass between them as in any View form. The test tag is the node's resource
 * id, as Compose's testTagsAsResourceId makes it, so flows find each by the
 * same id on both platforms.
 */
@Composable
private fun NativeField(
    field: Field, value: String, onChange: (String) -> Unit, tag: String, spoken: String, requester: FocusRequester,
    onFocus: (Boolean) -> Unit, placeholder: String, onNext: () -> Unit, made: (EditText) -> Unit,
) {
    val foreground = Theme.foreground.toArgb()
    val muted = Theme.mutedForeground.toArgb()
    val primary = Theme.primary.toArgb()
    val size = Type.body.fontSize.value
    val cursorWidth = with(LocalDensity.current) { 2.dp.roundToPx() }
    val changed by rememberUpdatedState(onChange)
    val focusChanged by rememberUpdatedState(onFocus)
    val next by rememberUpdatedState(onNext)
    val said by rememberUpdatedState(spoken)
    AndroidView(
        factory = { context ->
            SignInEditText(context).apply {
                fillable = field != Field.Server
                background = null
                setPadding(0, 0, 0, 0)
                // Before the input type, which would otherwise lose the
                // password's dots to a single line's transformation.
                isSingleLine = true
                when (field) {
                    // Kept out of autofill: password managers that guess put
                    // the username in it.
                    Field.Server -> {
                        inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_URI or InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS
                        imeOptions = EditorInfo.IME_ACTION_NEXT
                        importantForAutofill = View.IMPORTANT_FOR_AUTOFILL_NO
                    }
                    Field.Username -> {
                        inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS
                        imeOptions = EditorInfo.IME_ACTION_NEXT
                        setAutofillHints(View.AUTOFILL_HINT_USERNAME)
                        importantForAutofill = View.IMPORTANT_FOR_AUTOFILL_YES
                    }
                    Field.Password -> {
                        inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_PASSWORD
                        transformationMethod = HiddenPassword
                        imeOptions = EditorInfo.IME_ACTION_GO
                        setAutofillHints(View.AUTOFILL_HINT_PASSWORD)
                        importantForAutofill = View.IMPORTANT_FOR_AUTOFILL_YES
                    }
                    // A password manager offers to make one, and to save it
                    // once the form goes in.
                    Field.NewPassword, Field.Confirmation -> {
                        inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_PASSWORD
                        transformationMethod = HiddenPassword
                        imeOptions = if (field == Field.NewPassword) EditorInfo.IME_ACTION_NEXT else EditorInfo.IME_ACTION_GO
                        setAutofillHints(NEW_PASSWORD_HINT)
                        importantForAutofill = View.IMPORTANT_FOR_AUTOFILL_YES
                    }
                }
                // After the input type, which sets a password's to monospace.
                typeface = ResourcesCompat.getFont(context, R.font.geist)
                setTextSize(TypedValue.COMPLEX_UNIT_SP, size)
                setText(value)
                doAfterTextChanged { changed(it?.toString().orEmpty()) }
                setOnFocusChangeListener { _, has -> focusChanged(has) }
                // A hardware Enter comes as a press and a release, and the
                // release lands on the next field after the press moved the
                // focus there. Unhandled, a single-line EditText takes it as
                // moving the focus down again, past that field, so a release
                // without its press is dropped, and only the keyboard's
                // action or the press moves on.
                var enterPressed = false
                setOnKeyListener { _, code, event ->
                    if (code != KeyEvent.KEYCODE_ENTER && code != KeyEvent.KEYCODE_NUMPAD_ENTER) return@setOnKeyListener false
                    if (event.action == KeyEvent.ACTION_DOWN) {
                        enterPressed = true
                        return@setOnKeyListener false
                    }
                    val stray = !enterPressed
                    enterPressed = false
                    stray
                }
                setOnEditorActionListener { _, _, event ->
                    if (event == null || event.action == KeyEvent.ACTION_DOWN) next()
                    true
                }
                accessibilityDelegate = object : View.AccessibilityDelegate() {
                    override fun onInitializeAccessibilityNodeInfo(host: View, info: AccessibilityNodeInfo) {
                        super.onInitializeAccessibilityNodeInfo(host, info)
                        info.viewIdResourceName = tag
                        // The label above it, which the server's example
                        // address doesn't say.
                        info.hintText = said
                    }
                }
                made(this)
            }
        },
        Modifier.fillMaxWidth().focusRequester(requester),
        update = { view ->
            view.setTextColor(foreground)
            view.setHintTextColor(muted)
            view.hint = placeholder
            view.highlightColor = ColorUtils.setAlphaComponent(primary, 0x55)
            view.textCursorDrawable = GradientDrawable().apply {
                setColor(primary)
                setSize(cursorWidth, 0)
            }
            listOfNotNull(view.textSelectHandle, view.textSelectHandleLeft, view.textSelectHandleRight).forEach { it.setTint(primary) }
            if (view.text.toString() != value) {
                view.setText(value)
                view.setSelection(value.length)
            }
        },
    )
}

private fun EditText.focusAtEnd() {
    requestFocus()
    setSelection(length())
    context.getSystemService(InputMethodManager::class.java)?.showSoftInput(this, 0)
}

/**
 * The other accounts on this device, under the sign-in screen: those signed
 * in, a tap from their libraries, then those signed out, a tap from signing
 * in to them again. Pressing and holding a signed-out one offers to remove
 * it, as in the Account sheet, which can't be reached once every account is
 * signed out.
 */
@Composable
private fun OtherAccounts(enabled: Boolean, remove: (Account) -> Unit) {
    val model = LocalModel.current
    val others = model.signInScreenAccounts
    if (others.isEmpty()) return
    val removeLabel = text(R.string.remove_account)
    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
        Text(text(R.string.other_accounts), Modifier.semantics { heading() }, Theme.mutedForeground, style = Type.subheadline)
        Card {
            others.forEachIndexed { index, account ->
                if (index > 0) Hairline()
                val signedOut = model.isSignedOut(account)
                var menu by remember(account.id) { mutableStateOf(false) }
                val name = text(R.string.open_account, account.username, account.serverName)
                val spoken = if (signedOut) text(R.string.signed_out_spoken, name) else name
                Box {
                    CardRow(
                        { if (enabled) model.switchAccount(account.id) },
                        Modifier
                            .testTag(if (signedOut) "signin.signedOutAccount.${account.username}" else "signin.otherAccount")
                            .semantics {
                                contentDescription = spoken
                                if (signedOut) {
                                    customActions = listOf(
                                        CustomAccessibilityAction(removeLabel) {
                                            if (enabled) remove(account)
                                            enabled
                                        },
                                    )
                                }
                            },
                        text(if (signedOut) R.string.sign_in_again_hint else R.string.open_account_hint),
                        onLongClick = if (signedOut) ({ if (enabled) menu = true }) else null,
                    ) {
                        AccountAvatar(account, 32.dp)
                        Column(Modifier.weight(1f).clearAndSetSemantics {}, Arrangement.spacedBy(2.dp)) {
                            OneLine(account.username, style = Type.subheadline.semibold)
                            OneLine(
                                if (signedOut) text(R.string.signed_out_account, account.serverName) else account.serverName,
                                color = Theme.mutedForeground, style = Type.footnote,
                            )
                        }
                        Icon(Lucide.ChevronRight, 16.dp, tint = Theme.mutedForeground)
                    }
                    ChoiceMenu(menu, { menu = false }) {
                        MenuItem(
                            removeLabel, "account.remove",
                            {
                                menu = false
                                remove(account)
                            },
                            Lucide.Trash, destructive = true,
                        )
                    }
                }
            }
        }
    }
}

// Brand

@Composable
private fun Brand() {
    Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(16.dp)) {
        val shape = RoundedCornerShape(20.dp)
        Image(
            painterResource(R.drawable.logo), contentDescription = null,
            Modifier.shadow(24.dp, shape, ambientColor = Theme.primary, spotColor = Theme.primary).size(84.dp).clip(shape),
        )
        Wordmark(30.dp, showsMark = false)
        Text(text(R.string.tagline), color = Theme.mutedForeground, style = Type.callout)
    }
}

/** A soft glow of the primary color behind the brand. */
@Composable
private fun glow(): Brush {
    val radius = with(LocalDensity.current) { 420.dp.toPx() }
    val color = Theme.primary.copy(alpha = 0.16f)
    return remember(color, radius) {
        object : ShaderBrush() {
            override fun createShader(size: Size) = RadialGradientShader(
                Offset(size.width / 2, 0f), radius, listOf(color, color.copy(alpha = 0f)),
            )
        }
    }
}

/** "SHISHO 司書" beside the shelf mark, as the web app's logo draws it, a size that doesn't change. */
@Composable
fun Wordmark(size: Dp, modifier: Modifier = Modifier, showsMark: Boolean = true) {
    val name = text(R.string.app_name_spoken)
    Row(
        modifier.clearAndSetSemantics { contentDescription = name },
        Arrangement.spacedBy(size * 0.22f), Alignment.CenterVertically,
    ) {
        if (showsMark) {
            Box(Modifier.size(size * 1.05f)) {
                Image(painterResource(R.drawable.logo_mark), null, Modifier.fillMaxSize(), colorFilter = ColorFilter.tint(Theme.primary))
                Image(painterResource(R.drawable.logo_mark_details), null, Modifier.fillMaxSize())
            }
        }
        // 司書 sits raised beside the name, as the web app's superscript does.
        Text(
            buildAnnotatedString {
                withStyle(SpanStyle(Theme.foreground, fontFamily = Theme.wordmark, fontSize = fixed(size), letterSpacing = 0.05.em)) { append("SHISHO") }
                withStyle(SpanStyle(Theme.primary, fontFamily = Theme.wordmarkJp, fontSize = fixed(size * 0.5f), baselineShift = BaselineShift(0.7f))) { append("司書") }
            },
            // The shift is worked out from the line's own size.
            style = Type.body.copy(fontSize = fixed(16.dp)), maxLines = 1, softWrap = false,
        )
    }
}

/** androidx.autofill's HintConstants.AUTOFILL_HINT_NEW_PASSWORD, which View has no constant for. */
private const val NEW_PASSWORD_HINT = "newPassword"

/**
 * Says why the form asks for a new password, as the web's Password Reset
 * Required page does.
 */
@Composable
private fun PasswordResetHeading(username: String) {
    Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(6.dp)) {
        Text(
            text(R.string.password_reset_title), Modifier.testTag("signin.passwordReset").semantics { heading() },
            Theme.foreground, style = Type.title3.semibold, textAlign = TextAlign.Center,
        )
        Text(text(R.string.password_reset_message, username), color = Theme.mutedForeground, style = Type.subheadline, textAlign = TextAlign.Center)
    }
}

/**
 * An EditText that autofill can be kept out of: the server's address, which
 * password managers would otherwise guess is the username.
 */
private class SignInEditText(context: Context) : EditText(context) {
    var fillable = true

    override fun getAutofillType() = if (fillable) super.getAutofillType() else View.AUTOFILL_TYPE_NONE
}

/** How a page slides, as MainTabs' pages do. */
private val pageSlide = tween<IntOffset>(300, easing = FastOutSlowInEasing)

/**
 * A password's dots, a dot for each character from the first, without the
 * last one typed showing for a moment as Android's Show passwords setting
 * has it.
 */
private object HiddenPassword : PasswordTransformationMethod() {
    override fun onTextChanged(s: CharSequence?, start: Int, before: Int, count: Int) = Unit
}
