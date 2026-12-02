package com.shishobooks.shisho

import androidx.annotation.StringRes
import androidx.compose.ui.graphics.Color
import com.shishobooks.shisho.ui.Lucide
import kotlinx.serialization.Serializable

/**
 * How an account looks in its avatar, picked on this device: a color and an
 * icon, or the username's initial. The username is often the same on every
 * server, so a look tells the accounts apart at a glance. It's never sent to
 * the server.
 */
@Serializable
data class AccountLook(
    /** An [AccountColor]'s name, or null until one is picked: a color from the account's id. */
    val color: String? = null,
    /** An icon's name, or null for the username's initial. */
    val icon: String? = null,
) {
    val lucide: Lucide? get() = icons.keys.firstOrNull { it.name == icon }

    /** The color the avatar shows, which stays the same across launches. */
    fun tint(accountId: String): Color {
        AccountColor.entries.firstOrNull { it.name == color }?.let { return it.color }
        val hue = accountId.fold(0) { hash, c -> (hash * 31 + c.code) and 0xFFFF } % 360
        return Color.hsv(hue.toFloat(), 0.6f, 0.68f)
    }

    companion object {
        /** The icons offered, in the picker's order, and what TalkBack calls each. */
        val icons: Map<Lucide, Int> = linkedMapOf(
            Lucide.House to R.string.icon_house, Lucide.Building2 to R.string.icon_building, Lucide.Briefcase to R.string.icon_briefcase,
            Lucide.GraduationCap to R.string.icon_graduation_cap, Lucide.Library to R.string.icon_library, Lucide.BookOpen to R.string.icon_book,
            Lucide.Headphones to R.string.icon_headphones, Lucide.Server to R.string.icon_server, Lucide.Globe to R.string.icon_globe,
            Lucide.Star to R.string.icon_star, Lucide.Heart to R.string.icon_heart, Lucide.Sparkles to R.string.icon_sparkles,
            Lucide.Sun to R.string.icon_sun, Lucide.Moon to R.string.icon_moon, Lucide.Leaf to R.string.icon_leaf,
            Lucide.Mountain to R.string.icon_mountain, Lucide.Coffee to R.string.icon_coffee, Lucide.Rocket to R.string.icon_rocket,
            Lucide.Cat to R.string.icon_cat, Lucide.Dog to R.string.icon_dog, Lucide.Ghost to R.string.icon_ghost,
            Lucide.Music to R.string.icon_music, Lucide.Palette to R.string.icon_palette,
        )
    }
}

/** The colors an account can take: dark enough for a white icon on each, in either theme. */
enum class AccountColor(val color: Color, @StringRes val label: Int) {
    Red(Color(0xFFDB2626), R.string.color_red),
    Orange(Color(0xFFEB590D), R.string.color_orange),
    Amber(Color(0xFFD97805), R.string.color_amber),
    Green(Color(0xFF17A34A), R.string.color_green),
    Teal(Color(0xFF0D9487), R.string.color_teal),
    Sky(Color(0xFF0385C7), R.string.color_sky),
    Blue(Color(0xFF2663EB), R.string.color_blue),
    Indigo(Color(0xFF5C4FD1), R.string.color_indigo),
    Violet(Color(0xFF7D3BED), R.string.color_violet),
    Pink(Color(0xFFDB2678), R.string.color_pink),
    Brown(Color(0xFF8A5C38), R.string.color_brown),
    Slate(Color(0xFF475469), R.string.color_slate),
}
