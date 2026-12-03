package com.shishobooks.shisho.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.shishobooks.shisho.AccountColor
import com.shishobooks.shisho.AccountLook
import com.shishobooks.shisho.R
import com.shishobooks.shisho.core.Account

/** An account as a circle of its color with its icon, or its initial, in white. */
@Composable
fun AccountAvatar(account: Account, size: Dp) {
    val look = LocalModel.current.look(account.id)
    Box(Modifier.size(size).background(gradient(look.tint(account.id)), CircleShape).clearAndSetSemantics {}, Alignment.Center) {
        val icon = look.lucide
        if (icon != null) {
            FixedIcon(icon, size * 0.5f, tint = Color.White)
        } else {
            Text(initial(account), color = Color.White, style = Type.geist(fixed(size * 0.46f)).semibold, maxLines = 1)
        }
    }
}

private fun initial(account: Account): String = account.username.take(1).uppercase()

/** A little lighter at the top, as the iOS app's avatars are. */
private fun gradient(color: Color): Brush = Brush.verticalGradient(listOf(lerp(color, Color.White, 0.16f), color))

/** Picks an account's color and icon, shown in its avatar at once. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun LookSheet(account: Account, dismiss: () -> Unit) {
    val model = LocalModel.current
    val look = model.look(account.id)
    val tint = look.tint(account.id)
    Sheet(dismiss) { close ->
        SheetHeading(text(R.string.avatar)) { SmallPrimaryButton(text(R.string.done), close, Modifier.testTag("accountLook.done")) }
        Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).sheetEnd(), horizontalAlignment = Alignment.CenterHorizontally) {
            Column(
                Modifier.widthIn(max = 520.dp).padding(start = 20.dp, end = 20.dp, bottom = 24.dp),
                Arrangement.spacedBy(24.dp), Alignment.CenterHorizontally,
            ) {
                AccountAvatar(account, 88.dp)
                Section(text(R.string.avatar_color)) {
                    FlowRow(Modifier.padding(14.dp).fillMaxWidth(), Arrangement.spacedBy(12.dp), Arrangement.spacedBy(12.dp)) {
                        AccountColor.entries.forEach { color ->
                            Pick(text(color.label), look.color == color.name, "accountLook.color.${color.name.lowercase()}", { model.setLook(account.id, look.copy(color = color.name)) }) { on ->
                                Box(Modifier.size(36.dp).background(gradient(color.color), CircleShape), Alignment.Center) {
                                    if (on) FixedIcon(Lucide.Check, 18.dp, tint = Color.White)
                                }
                            }
                        }
                    }
                }
                Section(text(R.string.avatar_icon)) {
                    FlowRow(Modifier.padding(14.dp).fillMaxWidth(), Arrangement.spacedBy(12.dp), Arrangement.spacedBy(12.dp)) {
                        Pick(text(R.string.avatar_initial), look.lucide == null, "accountLook.icon.initial", { model.setLook(account.id, look.copy(icon = null)) }) { on ->
                            IconChoice(on, tint) { Text(initial(account), color = it, style = Type.geist(fixed(18.dp)).semibold, maxLines = 1) }
                        }
                        AccountLook.icons.forEach { (icon, label) ->
                            Pick(text(label), look.lucide == icon, "accountLook.icon.${icon.name.replaceFirstChar(Char::lowercase)}", { model.setLook(account.id, look.copy(icon = icon.name)) }) { on ->
                                IconChoice(on, tint) { FixedIcon(icon, 20.dp, tint = it) }
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun Section(title: String, content: @Composable ColumnScope.() -> Unit) {
    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
        Text(title, Modifier.semantics { heading() }, Theme.mutedForeground, style = Type.subheadline)
        Card(content = content)
    }
}

/** One of the colors or icons, marked while it's the account's. */
@Composable
private fun Pick(label: String, on: Boolean, tag: String, pick: () -> Unit, content: @Composable (on: Boolean) -> Unit) {
    Box(
        Modifier
            .testTag(tag)
            .size(48.dp)
            .clip(CircleShape)
            .selectable(on, role = Role.RadioButton, onClick = pick)
            .semantics { contentDescription = label },
        Alignment.Center,
    ) { content(on) }
}

@Composable
private fun IconChoice(on: Boolean, tint: Color, content: @Composable (Color) -> Unit) {
    Box(
        Modifier.size(44.dp).background(if (on) gradient(tint) else SolidColor(Theme.secondary), CircleShape).clearAndSetSemantics {}, Alignment.Center,
    ) { content(if (on) Color.White else Theme.foreground) }
}
