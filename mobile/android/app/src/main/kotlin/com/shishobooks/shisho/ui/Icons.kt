package com.shishobooks.shisho.ui

import androidx.annotation.DrawableRes
import androidx.compose.foundation.layout.size
import androidx.compose.material3.Icon
import androidx.compose.material3.LocalContentColor
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.sp
import com.shishobooks.shisho.R

/**
 * The web app's icons, Lucide, drawn the same way: a 24 point grid with a
 * stroke of 2 that scales with the icon. Add an entry naming the Lucide
 * icon's drawable, then run `mise android:icons`, which writes it from the
 * web app's lucide-react. A name ending in "_fill" is the icon filled.
 */
enum class Lucide(@DrawableRes val drawable: Int) {
    ArrowDown(R.drawable.lucide_arrow_down),
    ArrowDownRight(R.drawable.lucide_arrow_down_right),
    ArrowDownToLine(R.drawable.lucide_arrow_down_to_line),
    ArrowDownUp(R.drawable.lucide_arrow_down_up),
    ArrowUp(R.drawable.lucide_arrow_up),
    ArrowUpRight(R.drawable.lucide_arrow_up_right),
    Book(R.drawable.lucide_book),
    BookOpen(R.drawable.lucide_book_open),
    BookOpenCheck(R.drawable.lucide_book_open_check),
    Bookmark(R.drawable.lucide_bookmark),
    BookmarkPlus(R.drawable.lucide_bookmark_plus),
    Briefcase(R.drawable.lucide_briefcase),
    Building2(R.drawable.lucide_building_2),
    Cat(R.drawable.lucide_cat),
    ChartColumn(R.drawable.lucide_chart_column),
    Check(R.drawable.lucide_check),
    ChevronDown(R.drawable.lucide_chevron_down),
    ChevronLeft(R.drawable.lucide_chevron_left),
    ChevronRight(R.drawable.lucide_chevron_right),
    ChevronUp(R.drawable.lucide_chevron_up),
    ChevronsUpDown(R.drawable.lucide_chevrons_up_down),
    CircleAlert(R.drawable.lucide_circle_alert),
    CircleMinus(R.drawable.lucide_circle_minus),
    Clock(R.drawable.lucide_clock),
    ClockArrowUp(R.drawable.lucide_clock_arrow_up),
    CloudUpload(R.drawable.lucide_cloud_upload),
    Coffee(R.drawable.lucide_coffee),
    Dog(R.drawable.lucide_dog),
    Download(R.drawable.lucide_download),
    Ellipsis(R.drawable.lucide_ellipsis),
    File(R.drawable.lucide_file),
    FileSearch(R.drawable.lucide_file_search),
    FileX(R.drawable.lucide_file_x),
    Ghost(R.drawable.lucide_ghost),
    Globe(R.drawable.lucide_globe),
    GraduationCap(R.drawable.lucide_graduation_cap),
    GripVertical(R.drawable.lucide_grip_vertical),
    Headphones(R.drawable.lucide_headphones),
    Heart(R.drawable.lucide_heart),
    History(R.drawable.lucide_history),
    House(R.drawable.lucide_house),
    Languages(R.drawable.lucide_languages),
    Layers(R.drawable.lucide_layers),
    Leaf(R.drawable.lucide_leaf),
    Library(R.drawable.lucide_library),
    List(R.drawable.lucide_list),
    ListFilter(R.drawable.lucide_list_filter),
    ListMusic(R.drawable.lucide_list_music),
    ListPlus(R.drawable.lucide_list_plus),
    ListX(R.drawable.lucide_list_x),
    Lock(R.drawable.lucide_lock),
    LogOut(R.drawable.lucide_log_out),
    MessageCircleWarning(R.drawable.lucide_message_circle_warning),
    Minus(R.drawable.lucide_minus),
    Moon(R.drawable.lucide_moon),
    MoonFill(R.drawable.lucide_moon_fill),
    Mountain(R.drawable.lucide_mountain),
    Music(R.drawable.lucide_music),
    Palette(R.drawable.lucide_palette),
    Pause(R.drawable.lucide_pause),
    PauseFill(R.drawable.lucide_pause_fill),
    Pencil(R.drawable.lucide_pencil),
    Play(R.drawable.lucide_play),
    PlayFill(R.drawable.lucide_play_fill),
    Plus(R.drawable.lucide_plus),
    Redo2(R.drawable.lucide_redo_2),
    Refresh(R.drawable.lucide_refresh_cw),
    Rocket(R.drawable.lucide_rocket),
    RotateCcw(R.drawable.lucide_rotate_ccw),
    RotateCw(R.drawable.lucide_rotate_cw),
    Search(R.drawable.lucide_search),
    SearchX(R.drawable.lucide_search_x),
    Server(R.drawable.lucide_server),
    Settings(R.drawable.lucide_settings),
    Share(R.drawable.lucide_share),
    SkipBack(R.drawable.lucide_skip_back),
    SkipForward(R.drawable.lucide_skip_forward),
    Speaker(R.drawable.lucide_speaker),
    Sparkles(R.drawable.lucide_sparkles),
    Square(R.drawable.lucide_square),
    SquareCheck(R.drawable.lucide_square_check_big),
    Star(R.drawable.lucide_star),
    StarOff(R.drawable.lucide_star_off),
    StarFill(R.drawable.lucide_star_fill),
    StarHalfFill(R.drawable.lucide_star_half_fill),
    Sun(R.drawable.lucide_sun),
    Tags(R.drawable.lucide_tags),
    Trash(R.drawable.lucide_trash_2),
    TriangleAlert(R.drawable.lucide_triangle_alert),
    Undo2(R.drawable.lucide_undo_2),
    Upload(R.drawable.lucide_upload),
    User(R.drawable.lucide_user),
    UserX(R.drawable.lucide_user_x),
    Users(R.drawable.lucide_users),
    Wifi(R.drawable.lucide_wifi),
    WifiOff(R.drawable.lucide_wifi_off),
    X(R.drawable.lucide_x),
}

/**
 * A Lucide icon, size across at the default text size, growing with the
 * user's text size. It's decorative: the control it's in carries the label.
 */
@Composable
fun Icon(icon: Lucide, size: Dp, modifier: Modifier = Modifier, tint: Color = LocalContentColor.current) {
    val scaled = with(LocalDensity.current) { size.value.sp.toDp() }
    FixedIcon(icon, scaled, modifier, tint)
}

/**
 * A Lucide icon that stays its size, for one in a fixed-size frame, such as
 * a cover's ribbon.
 */
@Composable
fun FixedIcon(icon: Lucide, size: Dp, modifier: Modifier = Modifier, tint: Color = LocalContentColor.current) {
    Icon(painterResource(icon.drawable), contentDescription = null, modifier = modifier.size(size), tint = tint)
}
