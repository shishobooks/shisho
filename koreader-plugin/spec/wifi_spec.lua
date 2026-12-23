-- How the plugin gets online (ADR 0029).
local Wifi = require("shisho/wifi")

-- kobo is a Kobo or Cervantes, or a Kindle with scan_freezes false, with Wi-Fi off and KOReader's Turn on
-- left at its default, with overrides.
local function kobo(context, overrides)
    local facts = {
        context = context,
        online = false,
        restore = true,
        reconnect = true,
        seamless = true,
        turn_on = false,
        koreader_reconnecting = false,
        can_block = true,
        scan_freezes = true,
        can_turn_on = true,
    }
    for key, value in pairs(overrides or {}) do facts[key] = value end
    return facts
end

-- other is an e-reader without KOReader's background reconnect, such as a
-- reMarkable.
local function other(context, overrides)
    local facts = kobo(context, { restore = false, reconnect = false })
    for key, value in pairs(overrides or {}) do facts[key] = value end
    return facts
end

-- android can't turn Wi-Fi on without the person, in the system's settings.
local function android(context, overrides)
    local facts = other(context, { seamless = false })
    for key, value in pairs(overrides or {}) do facts[key] = value end
    return facts
end

return {
    ["Wi-Fi that's already on is used as it is"] = function()
        for __, context in ipairs({ "away", "asleep", "tapped" }) do
            assert_eq(Wifi.plan(kobo(context, { online = true })), "run", context)
            assert_eq(Wifi.plan(android(context, { online = true })), "run", context)
        end
    end,

    ["something tapped reconnects in the background, whatever Turn on says"] = function()
        assert_eq(Wifi.plan(kobo("tapped")), "reconnect")
        assert_eq(Wifi.plan(kobo("tapped", { turn_on = true })), "reconnect")
    end,

    ["something tapped goes KOReader's usual way without the background reconnect"] = function()
        assert_eq(Wifi.plan(other("tapped")), "usual")
        assert_eq(Wifi.plan(android("tapped")), "usual")
        assert_eq(Wifi.plan(kobo("tapped", { reconnect = false })), "usual",
            "a network manager function the reconnect needs is missing")
    end,

    ["a sync while away reconnects in the background without Turn on"] = function()
        assert_eq(Wifi.plan(kobo("away")), "reconnect")
    end,

    ["a sync while away needs Turn on without the background reconnect"] = function()
        assert_eq(Wifi.plan(other("away")), nil)
        assert_eq(Wifi.plan(other("away", { turn_on = true })), "usual")
        assert_eq(Wifi.plan(kobo("away", { reconnect = false })), nil,
            "a network manager function the reconnect needs is missing")
        assert_eq(Wifi.plan(kobo("away", { reconnect = false, turn_on = true })), "usual")
    end,

    ["a sync while away never turns Wi-Fi on where that needs the person"] = function()
        assert_eq(Wifi.plan(android("away")), nil)
        assert_eq(Wifi.plan(android("away", { turn_on = true })), nil)
        assert_eq(Wifi.plan(android("asleep", { turn_on = true })), nil)
    end,

    ["behind the sleep screen, KOReader's blocking wait runs with Turn on assumed"] = function()
        local action, assume = Wifi.plan(kobo("asleep"))
        assert_eq(action, "block")
        assert_eq(assume, true)
        action, assume = Wifi.plan(kobo("asleep", { turn_on = true }))
        assert_eq(action, "block")
        assert_eq(assume, false, "nothing to assume when Turn on is set")
    end,

    ["behind the sleep screen, a background reconnect known to work is waited for instead of a scan"] = function()
        assert_eq(Wifi.plan(kobo("asleep", { reconnect_known = true })), "block_reconnect")
        assert_eq(Wifi.plan(kobo("asleep", { reconnect_known = true, turn_on = true })), "block_reconnect")
        assert_eq(Wifi.plan(kobo("asleep", { reconnect_known = true, can_block = false })), "block_reconnect",
            "KOReader's blocking wait isn't needed")
        assert_eq(Wifi.plan(kobo("asleep", { reconnect_known = true, reconnect = false })), "block")
        assert_eq(Wifi.plan(kobo("asleep", { reconnect_known = true, koreader_reconnecting = true })), nil)
        assert_eq(Wifi.plan(other("asleep", { reconnect_known = true })), nil)
        assert_eq(Wifi.plan(kobo("asleep", { reconnect_known = true, scan_freezes = false })), "block",
            "a Kindle's own Wi-Fi service scans, which doesn't freeze it")
    end,

    ["Wi-Fi that went off early in a reconnect was taken by something else"] = function()
        local base = { kobo = true, on = false, seen_on = true, elapsed = 4 }
        local function with(changes)
            local o = {}
            for k, v in pairs(base) do o[k] = v end
            for k, v in pairs(changes) do o[k] = v end
            return o
        end
        assert_eq(Wifi.takenAway(with{}), true)
        assert_eq(Wifi.takenAway(with{ on = true }), false)
        assert_eq(Wifi.takenAway(with{ seen_on = false }), false, "the radio takes a few seconds to come on")
        assert_eq(Wifi.takenAway(with{ seen_on = false, elapsed = Wifi.RADIO_ON_BY }), true,
            "it went on and off between looks")
        assert_eq(Wifi.takenAway(with{ elapsed = Wifi.GIVES_UP_AFTER }), false,
            "a Kobo's reconnect turns Wi-Fi off itself when it finds no network")
        assert_eq(Wifi.takenAway(with{ announced = true }), false, "someone turned it off in KOReader")
        assert_eq(Wifi.takenAway(with{ again = true }), false, "it reconnects once")
        assert_eq(Wifi.takenAway(with{ kobo = false }), false, "the timings are a Kobo's")
        assert_eq(Wifi.takenAway(with{ connected = true, elapsed = 60 }), true,
            "once connected, the reconnect is done and turns nothing off")
    end,

    ["behind the sleep screen without the background reconnect, Turn on is still needed"] = function()
        assert_eq(Wifi.plan(other("asleep")), nil)
        local action, assume = Wifi.plan(other("asleep", { turn_on = true }))
        assert_eq(action, "block")
        assert_eq(assume, false)
    end,

    ["behind the sleep screen without KOReader's blocking wait, nothing turns Wi-Fi on"] = function()
        assert_eq(Wifi.plan(kobo("asleep", { can_block = false })), nil)
    end,

    ["KOReader's own reconnect at wake is waited for, never taken over"] = function()
        assert_eq(Wifi.plan(kobo("tapped", { koreader_reconnecting = true })), "wait")
        assert_eq(Wifi.plan(kobo("away", { koreader_reconnecting = true })), "wait")
        assert_eq(Wifi.plan(kobo("asleep", { koreader_reconnecting = true })), nil,
            "the blocking wait would take KOReader's reconnect over, and waiting would let the device sleep first")
    end,

    ["once the background reconnect gives up, something tapped goes KOReader's usual way"] = function()
        assert_eq(Wifi.fallback(kobo("tapped")), "usual")
        assert_eq(Wifi.fallback(kobo("tapped", { turn_on = true })), "usual")
    end,

    ["once the background reconnect gives up, a sync while away turns Wi-Fi on directly"] = function()
        assert_eq(Wifi.fallback(kobo("away")), "turn_on")
        assert_eq(Wifi.fallback(kobo("away", { can_turn_on = false, turn_on = true })), "usual",
            "without the direct turn-on, KOReader's documented call, under Turn on")
        assert_eq(Wifi.fallback(kobo("away", { can_turn_on = false })), nil)
    end,

    ["whether a sync while away can turn Wi-Fi on by itself"] = function()
        assert_eq(Wifi.turnsOnByItself(kobo("away")), true)
        assert_eq(Wifi.turnsOnByItself(kobo("asleep")), true)
        assert_eq(Wifi.turnsOnByItself(kobo("away", { online = true, koreader_reconnecting = true })), true,
            "as if Wi-Fi were off")
        assert_eq(Wifi.turnsOnByItself(other("away")), false)
        assert_eq(Wifi.turnsOnByItself(other("away", { turn_on = true })), true)
        assert_eq(Wifi.turnsOnByItself(android("away", { turn_on = true })), false)
    end,

    ["a missing network manager function means the setting can't turn Wi-Fi on"] = function()
        assert_eq(Wifi.turnsOnByItself(kobo("away", { reconnect = false })), false)
        assert_eq(Wifi.turnsOnByItself(kobo("away", { reconnect = false, turn_on = true })), true)
        assert_eq(Wifi.turnsOnByItself(kobo("asleep", { can_block = false })), false)
        assert_eq(Wifi.note(kobo("away", { reconnect = false })), "asks")
        assert_eq(Wifi.note(kobo("asleep", { can_block = false })), "cannot")
    end,

    ["once KOReader's own reconnect gives up, only something tapped carries on"] = function()
        assert_eq(Wifi.afterWaitFailed("tapped"), "usual")
        assert_eq(Wifi.afterWaitFailed("away"), nil)
        assert_eq(Wifi.afterWaitFailed("asleep"), nil)
    end,

    ["only Wi-Fi the plugin turned on for a sync while away goes off again"] = function()
        assert_eq(Wifi.afterConnected{ owned = true, away = true }, "turn_off")
        assert_eq(Wifi.afterConnected{ owned = false, away = true }, nil, "KOReader's own connection")
        assert_eq(Wifi.afterConnected{ owned = true, away = true, radio_was_on = true }, "restore_note",
            "Wi-Fi was already on, and KOReader's note of it stays as it was")
        assert_eq(Wifi.afterConnected{ owned = true, away = true, tapped = true }, nil,
            "something tapped that joined keeps it, noted as on")
        assert_eq(Wifi.afterConnected{ owned = true, tapped = true }, nil, "something tapped keeps it, noted as on")
        assert_eq(Wifi.afterConnected{ owned = true, away = true, held = true }, "restore_note",
            "Wi-Fi a wake in the file browser turned on stays on for a while, noted as it was")
        assert_eq(Wifi.afterConnected{ owned = true, away = true, held = true, tapped = true }, "release",
            "something tapped that joined keeps it on for good")
    end,

    ["Wi-Fi the plugin turned on and still holds is waited for, not turned on again"] = function()
        for __, context in ipairs({ "away", "tapped" }) do
            assert_eq(Wifi.plan(kobo(context, { held = true })), "wait", context)
        end
        assert_eq(Wifi.plan(kobo("asleep", { held = true })), nil, "never waited for behind the sleep screen")
        assert_eq(Wifi.plan(kobo("away", { held = true, online = true })), "run")
        assert_eq(Wifi.turnsOnByItself(kobo("away", { held = true })), true, "it's off again once the window ends")
    end,

    ["a check the person is waiting on gives up rather than freeze the screen connecting"] = function()
        assert_eq(Wifi.fallback(kobo("away", { check = true, reconnect_known = true })), nil,
            "the background reconnect has connected here before, so it's out of range")
        assert_eq(Wifi.fallback(kobo("away", { check = true })), "turn_on",
            "it never has, so the network is likely saved only in KOReader")
        assert_eq(Wifi.fallback(kobo("tapped", { check = true, reconnect_known = true })), "usual",
            "something tapped still does")
    end,

    ["only Wi-Fi a wake in the file browser turned on is held"] = function()
        local base = { hold = true, context = "away", action = "reconnect", radio_was_on = false }
        local function with(changes)
            local o = {}
            for k, v in pairs(base) do o[k] = v end
            for k, v in pairs(changes) do o[k] = v end
            return o
        end
        assert_eq(Wifi.holds(with{}), true)
        assert_eq(Wifi.holds(with{ action = "usual" }), true)
        assert_eq(Wifi.holds(with{ hold = false }), false, "with a book open, it goes off after the check")
        assert_eq(Wifi.holds(with{ action = "wait" }), false, "KOReader's own connection isn't the plugin's")
        assert_eq(Wifi.holds(with{ action = "run" }), false, "nor Wi-Fi that's already up")
        assert_eq(Wifi.holds(with{ radio_was_on = true }), false, "nor Wi-Fi that was on before")
        assert_eq(Wifi.holds(with{ context = "tapped" }), false)
    end,

    ["KOReader's Restore Wi-Fi connection on resume is known to be coming"] = function()
        assert_eq(Wifi.koreaderRestores(kobo("away", { koreader_reconnecting = true })), true)
        assert_eq(Wifi.koreaderRestores(kobo("away", { was_on = true, auto_restore = true })), true,
            "before KOReader has started it")
        assert_eq(Wifi.koreaderRestores(kobo("away", { was_on = true })), false, "the setting is off")
        assert_eq(Wifi.koreaderRestores(kobo("away", { auto_restore = true })), false, "Wi-Fi wasn't on")
        assert_eq(Wifi.koreaderRestores(other("away", { was_on = true, auto_restore = true })), false,
            "the device has no background reconnect")
    end,

    ["a setting that syncs while away explains why it can't turn Wi-Fi on"] = function()
        assert_eq(Wifi.note(kobo("away")), nil)
        assert_eq(Wifi.note(other("away", { turn_on = true })), nil)
        assert_eq(Wifi.note(other("away")), "asks", "setting Turn on would let it")
        assert_eq(Wifi.note(android("away")), "cannot", "nothing would let it")
        assert_eq(Wifi.note(android("away", { turn_on = true })), "cannot")
    end,
}
