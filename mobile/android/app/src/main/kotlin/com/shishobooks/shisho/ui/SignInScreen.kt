package com.shishobooks.shisho.ui

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CenterAlignedTopAppBar
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.autofill.ContentType
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.graphics.RadialGradientShader
import androidx.compose.ui.graphics.ShaderBrush
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.contentType
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.BaselineShift
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.em
import com.shishobooks.shisho.R
import com.shishobooks.shisho.SignInProblem
import com.shishobooks.shisho.core.ApiError

private enum class Field { Server, Username, Password }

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
    val busy = model.signingIn
    val problem = model.signInProblem
    var focused by remember { mutableStateOf<Field?>(null) }
    val requesters = remember { Field.entries.associateWith { FocusRequester() } }
    val focus = LocalFocusManager.current
    val haptics = LocalHapticFeedback.current
    val canSubmit = !busy && server.isNotEmpty() && username.isNotEmpty() && password.isNotEmpty()

    fun submit() {
        if (canSubmit) model.signIn(server, username, password)
    }

    // Once for each, not again when the phone turns.
    var felt by remember { mutableStateOf(problem) }
    LaunchedEffect(problem) {
        if (problem != null && problem !== felt) haptics.performHapticFeedback(HapticFeedbackType.Reject)
        felt = problem
    }

    Column(Modifier.fillMaxSize().background(Theme.background).background(glow())) {
        if (adding) {
            CenterAlignedTopAppBar(
                title = { Text(text(R.string.add_server), style = Type.headline.semibold) },
                navigationIcon = { BarButton(Lucide.X, text(R.string.cancel), model::closeAddAccount, Modifier.testTag("signin.cancel")) },
                windowInsets = topBarInsets(),
                colors = TopAppBarDefaults.topAppBarColors(containerColor = Color.Transparent),
            )
        }
        val insets = WindowInsets.safeDrawing.only(if (adding) WindowInsetsSides.Horizontal + WindowInsetsSides.Bottom else WindowInsetsSides.Horizontal + WindowInsetsSides.Vertical)
        Column(Modifier.weight(1f).windowInsetsPadding(insets)) {
            BoxWithConstraints(Modifier.weight(1f)) {
                val height = maxHeight
                Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()), horizontalAlignment = Alignment.CenterHorizontally) {
                    Column(
                        Modifier
                            .widthIn(max = 460.dp)
                            // Centered where the screen is taller than the
                            // form, as a tablet's is.
                            .then(if (Theme.tablet || !adding) Modifier.heightIn(min = height) else Modifier)
                            .padding(horizontal = 24.dp)
                            .padding(top = if (adding) 8.dp else 64.dp, bottom = if (adding) 32.dp else 24.dp),
                        Arrangement.spacedBy(26.dp, if (Theme.tablet || !adding) Alignment.CenterVertically else Alignment.Top),
                        Alignment.CenterHorizontally,
                    ) {
                        if (adding) {
                            Text(text(R.string.add_server_hint), color = Theme.mutedForeground, style = Type.subheadline, textAlign = TextAlign.Center)
                        } else {
                            Brand()
                            if (signedOut != null && problem == null) {
                                if (model.serverReplacedAccountId == signedOut.id) {
                                    NoticeCard(
                                        text(R.string.server_replaced_notice, signedOut.host, signedOut.username), Lucide.Server,
                                        Modifier.testTag("signin.serverReplaced"), Theme.primary,
                                    )
                                } else {
                                    NoticeCard(
                                        text(R.string.signed_out_notice, signedOut.username, signedOut.host), Lucide.UserX,
                                        Modifier.testTag("signin.signedOut"), Theme.primary,
                                    )
                                }
                            }
                        }
                        Column(verticalArrangement = Arrangement.spacedBy(16.dp)) {
                            Input(
                                text(R.string.server), Lucide.Server, server, { server = it }, "signin.server", requesters.getValue(Field.Server),
                                focused == Field.Server, { if (it) focused = Field.Server else if (focused == Field.Server) focused = null },
                                spoken = text(R.string.server_address), placeholder = text(R.string.server_example),
                                keyboard = KeyboardOptions(KeyboardCapitalization.None, autoCorrectEnabled = false, KeyboardType.Uri, ImeAction.Next),
                            ) { requesters.getValue(Field.Username).requestFocus() }
                            Input(
                                text(R.string.username), Lucide.User, username, { username = it }, "signin.username", requesters.getValue(Field.Username),
                                focused == Field.Username, { if (it) focused = Field.Username else if (focused == Field.Username) focused = null },
                                placeholder = text(R.string.username), autofill = ContentType.Username,
                                keyboard = KeyboardOptions(KeyboardCapitalization.None, autoCorrectEnabled = false, KeyboardType.Text, ImeAction.Next),
                            ) { requesters.getValue(Field.Password).requestFocus() }
                            Input(
                                text(R.string.password), Lucide.Lock, password, { password = it }, "signin.password", requesters.getValue(Field.Password),
                                focused == Field.Password, { if (it) focused = Field.Password else if (focused == Field.Password) focused = null },
                                placeholder = text(R.string.password), autofill = ContentType.Password,
                                keyboard = KeyboardOptions(KeyboardCapitalization.None, autoCorrectEnabled = false, KeyboardType.Password, ImeAction.Go),
                                shown = PasswordVisualTransformation('•'), onNext = ::submit,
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
                            PrimaryButton(::submit, Modifier.testTag("signin.submit"), enabled = canSubmit) {
                                if (busy) {
                                    val signingIn = text(R.string.signing_in)
                                    CircularProgressIndicator(
                                        Modifier.size(22.dp).semantics { contentDescription = signingIn }, color = Theme.primaryForeground, strokeWidth = 2.5.dp,
                                    )
                                } else {
                                    Text(text(R.string.sign_in))
                                }
                            }
                            Text(text(R.string.sign_in_hint), color = Theme.mutedForeground, style = Type.footnote, textAlign = TextAlign.Center)
                        }
                        // Not while a sign-in is under way, whose answer would
                        // open its account over the one picked.
                        if (!adding) OtherAccounts(enabled = !busy)
                    }
                }
            }
            if (focused != null) {
                KeyboardBar(
                    first = focused == Field.entries.first(), last = focused == Field.entries.last(),
                    move = { step -> focused?.let { Field.entries.getOrNull(it.ordinal + step) }?.let { requesters.getValue(it).requestFocus() } },
                    done = { focus.clearFocus() },
                )
            }
        }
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
    label: String, icon: Lucide, value: String, onChange: (String) -> Unit, tag: String, requester: FocusRequester,
    focused: Boolean, onFocus: (Boolean) -> Unit, placeholder: String, keyboard: KeyboardOptions, spoken: String = label,
    autofill: ContentType? = null, shown: VisualTransformation = VisualTransformation.None, onNext: () -> Unit,
) {
    val outline by animateColorAsState(if (focused) Theme.primary else Theme.input, label = "outline")
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        // The field says its own name.
        Text(label, Modifier.clearAndSetSemantics {}, style = Type.subheadline.medium)
        BasicTextField(
            value, onChange,
            Modifier
                .testTag(tag)
                .focusRequester(requester)
                .onFocusChanged { onFocus(it.isFocused) }
                .semantics {
                    contentDescription = spoken
                    if (autofill != null) contentType = autofill
                },
            singleLine = true,
            textStyle = Type.body.copy(color = Theme.foreground),
            cursorBrush = SolidColor(Theme.primary),
            keyboardOptions = keyboard,
            keyboardActions = KeyboardActions { onNext() },
            visualTransformation = shown,
        ) { field ->
            Row(
                Modifier
                    .fillMaxWidth()
                    .heightIn(min = 50.dp)
                    .background(Theme.card, Theme.controlShape)
                    .border(if (focused) 1.5.dp else 1.dp, outline, Theme.controlShape)
                    .padding(horizontal = 14.dp, vertical = 8.dp),
                Arrangement.spacedBy(12.dp), Alignment.CenterVertically,
            ) {
                Icon(icon, 18.dp, tint = if (focused) Theme.primary else Theme.mutedForeground)
                Box(Modifier.weight(1f)) {
                    if (value.isEmpty()) OneLine(placeholder, Modifier.clearAndSetSemantics {}, Theme.mutedForeground, Type.body)
                    field()
                }
            }
        }
    }
}

/**
 * The accounts still signed in on this device, under the sign-in screen for
 * an account whose sign-in ended, so the user's other libraries stay a tap
 * away.
 */
@Composable
private fun OtherAccounts(enabled: Boolean) {
    val model = LocalModel.current
    val others = model.otherSignedInAccounts
    if (others.isEmpty()) return
    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
        Text(text(R.string.other_accounts), Modifier.semantics { heading() }, Theme.mutedForeground, style = Type.subheadline)
        Card {
            others.forEachIndexed { index, account ->
                if (index > 0) Hairline()
                val spoken = text(R.string.open_account, account.username, account.host)
                CardRow(
                    { if (enabled) model.switchAccount(account.id) },
                    Modifier.testTag("signin.otherAccount").semantics { contentDescription = spoken }, text(R.string.open_account_hint),
                ) {
                    AccountAvatar(account, 32.dp)
                    Column(Modifier.weight(1f).clearAndSetSemantics {}, Arrangement.spacedBy(2.dp)) {
                        OneLine(account.username, style = Type.subheadline.semibold)
                        OneLine(account.host, color = Theme.mutedForeground, style = Type.footnote)
                    }
                    Icon(Lucide.ChevronRight, 16.dp, tint = Theme.mutedForeground)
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
