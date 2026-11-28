/// Which Library the Library tab opens on for an account with none picked
/// on this device.
enum LibraryChoice {
    /// The Library to open on, and keep as the device's pick, once a sync
    /// ends for an account with no pick yet (picked nil): the user's default
    /// when that sync brought the first copy, as the web opens on it, or
    /// else the one showing, so a default set on the web later never moves
    /// someone mid-use. Nil when the device already has a pick.
    static func afterSync(picked: Int?, showing: Int, firstCopy: Bool, defaultLibrary: Int?) -> Int? {
        guard picked == nil else { return nil }
        return firstCopy ? defaultLibrary ?? showing : showing
    }
}
