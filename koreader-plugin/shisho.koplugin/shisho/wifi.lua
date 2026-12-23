--[[--
How the plugin gets online (ADR 0029), from plain facts about the device and
KOReader's network manager. No UI: main.lua gathers the facts and carries out
what this decides, so no sync code calls the network manager itself.

There are three contexts: "away", a sync while the person is away and the
device awake; "asleep", a sync behind the sleep screen, which must finish
before the device sleeps; and "tapped", something the person tapped that
needs the network. The facts are { context, online (connected and reaching
the internet), restore (the device has KOReader's background reconnect:
Kobo, Kindle, Cervantes), reconnect (restore, and the network manager has
every function the reconnect needs), seamless (Wi-Fi turns on without the
person, unlike Android's system settings), turn_on (KOReader's Action when
Wi-Fi is off is Turn on), koreader_reconnecting (KOReader's own reconnect at
wake is under way), held (Wi-Fi the plugin turned on at a wake in the file
browser is on, or coming on, and held for a while), was_on (KOReader's note
that Wi-Fi was on), auto_restore (KOReader's Restore Wi-Fi connection on
resume), check (a check for a newer place the person is waiting on),
reconnect_known (the background reconnect reaches the network the device was
last on), can_block (KOReader's blocking wait exists), scan_freezes (that
wait's scan can freeze the device, as everywhere but on a Kindle, whose own
Wi-Fi service scans), can_turn_on (KOReader's direct turn-on exists) }.
]]
local Wifi = {}

-- RECONNECT_TIMEOUT is how many seconds the background reconnect gets before
-- the plugin falls back. KOReader's own check waits up to 45 seconds and
-- reports no failure. A Kobo's reconnect waits up to 15 seconds for its
-- network before asking for an address, so this leaves room for both.
Wifi.RECONNECT_TIMEOUT = 30

-- ONLINE_EVERY is how often, and ONLINE_WAIT for how many seconds at most,
-- the plugin looks whether Wi-Fi reaches the internet once KOReader says
-- it's connected. KOReader's check only waits for an address on the
-- network, and a Kobo's background reconnect has one a moment before it can
-- reach anything. Each look is a lookup that waits on the network's DNS, so
-- one that takes SLOW_LOOKUP seconds or more ends the wait, and ONLINE_POLLS
-- bounds the looks where the clock doesn't move between them.
Wifi.ONLINE_EVERY = 0.5
Wifi.ONLINE_WAIT = 15
Wifi.SLOW_LOOKUP = 3
Wifi.ONLINE_POLLS = 30

-- WAIT_POLLS is how many times, a second apart, the plugin looks for the
-- connection KOReader's own reconnect at wake is making, past KOReader's
-- 45 seconds.
Wifi.WAIT_POLLS = 60

-- WATCH_EVERY and WATCH_POLLS are how often, and how many times, the plugin
-- looks whether a connection KOReader is making the usual way failed, which
-- KOReader reports to no one. That way may first ask, and the person may
-- take a while to answer.
Wifi.WATCH_EVERY = 15
Wifi.WATCH_POLLS = 40

-- BLOCK_EVERY is how often, and BLOCK_POLLS how many times, the plugin looks
-- for the background reconnect's connection behind the sleep screen, where
-- the device does nothing else meanwhile: RECONNECT_TIMEOUT at most.
Wifi.BLOCK_EVERY = 0.25
Wifi.BLOCK_POLLS = Wifi.RECONNECT_TIMEOUT / Wifi.BLOCK_EVERY

-- START_AGAIN_AFTER is how many seconds after something took Wi-Fi away the
-- plugin reconnects, so what took it is done with the radio.
Wifi.START_AGAIN_AFTER = 5

-- GIVES_UP_AFTER is how many seconds a script that reconnects waits for a
-- network at least before it gives up and turns Wi-Fi off.
Wifi.GIVES_UP_AFTER = 15

-- SWITCHING_EVERY is how often, and SWITCHING_POLLS how many times, a
-- reconnect about to start looks whether a script is still turning the radio
-- on or off.
Wifi.SWITCHING_EVERY = 0.5
Wifi.SWITCHING_POLLS = 20

--[[--
plan is how to get online: "run" on Wi-Fi that's already up; "wait" for
KOReader's own reconnect at wake; "reconnect" in the background;
"block_reconnect" to do that while holding up the device; "block" on
KOReader's blocking wait, with a second value saying whether Turn on is
assumed for it; "usual" for KOReader's documented calls, which follow Turn
on; or nil to stay offline.

Choosing a setting that turns Wi-Fi on, or tapping something that needs the
network, is the permission to turn it on, but only where KOReader's
background reconnect lets the plugin do it without getting in the way.
Elsewhere KOReader's Turn on decides, as it always did, and a sync while away
never turns Wi-Fi on where that needs the person.

Behind the sleep screen, KOReader's blocking wait scans for networks, and
that scan freezes a Kobo for minutes, past the power button, when Wi-Fi goes
off under it. So where a scan can do that, it's only for a device whose
background reconnect isn't known to reach the network it was last on, which
may be saved only in KOReader.
]]
function Wifi.plan(facts)
    if facts.online then return "run" end
    -- KOReader's own reconnect is left to finish: the blocking wait would
    -- cancel it and take it over, and another reconnect would collide.
    -- Wi-Fi the plugin turned on and holds, still coming up, is the same
    -- connection: starting another would connect twice. Behind the sleep
    -- screen there's no waiting, which would let the device sleep first.
    if facts.koreader_reconnecting or facts.held then
        return facts.context ~= "asleep" and "wait" or nil
    end
    if facts.context == "asleep" then
        if facts.seamless and facts.reconnect and facts.reconnect_known and facts.scan_freezes then
            return "block_reconnect"
        end
        if not facts.seamless or not facts.can_block then return nil end
        if facts.restore then return "block", not facts.turn_on end
        if facts.turn_on then return "block", false end
        return nil
    end
    if facts.context == "tapped" then
        return facts.reconnect and "reconnect" or "usual"
    end
    if not facts.seamless then return nil end
    if facts.reconnect then return "reconnect" end
    if facts.turn_on then return "usual" end
    return nil
end

--[[--
fallback is what to do once the background reconnect gave up, as with a
network saved only in KOReader, which a Kobo's own reconnect doesn't know:
something tapped goes KOReader's usual way, which may ask; a sync while away
turns Wi-Fi on directly, with KOReader's Connecting message, or the usual
way under Turn on when the direct turn-on is missing. A check for a newer
place gives up instead where the background reconnect has connected before,
so its failing means out of range: on a Kobo, the direct turn-on would scan
for networks, freezing the screen the person is using, for nothing. Where
it never has, the network is likely saved only in KOReader, and only the
direct turn-on reaches it.
]]
function Wifi.fallback(facts)
    if facts.context == "tapped" then return "usual" end
    if facts.check and facts.reconnect_known then return nil end
    if facts.can_turn_on then return "turn_on" end
    if facts.turn_on then return "usual" end
    return nil
end

--[[--
takenAway reports whether something else turned Wi-Fi off under a background
reconnect, which then can't connect, from opts { script (that reconnect is a
script, as on a Kobo), on (Wi-Fi is on now), stranded (how many looks in a row
found the script waiting for a network with Wi-Fi off, twice being more than
the moment between its steps), done_after (how many seconds after it began the
script was over with Wi-Fi off, at most, or nil if it isn't or that isn't
known), connected (it had connected, so its script is done), announced (KOReader announced Wi-Fi going off, as when the person turns
it off), again (it already happened to this reconnect) }. A script that gives
up turns Wi-Fi off as its last step, so it's never left waiting, and one over
sooner than it gives up had connected. A Bluetooth
plugin on a Kobo whose Wi-Fi and Bluetooth share a radio takes it away: it
turns Wi-Fi on to start Bluetooth, and off again after, without telling
KOReader.
]]
function Wifi.takenAway(opts)
    if not opts.script or opts.on or opts.announced or opts.again then return false end
    if opts.connected or opts.stranded >= 2 then return true end
    return opts.done_after ~= nil and opts.done_after < Wifi.GIVES_UP_AFTER
end

-- afterWaitFailed is what to do once KOReader's own reconnect, which the
-- plugin waited for, gave up: something tapped goes KOReader's usual way,
-- and a sync while away leaves Wi-Fi to KOReader.
function Wifi.afterWaitFailed(context)
    return context == "tapped" and "usual" or nil
end

--[[--
afterConnected is what follows once everything waiting on a connection the
plugin made (owned) has run, from opts { owned, away (a sync while the
person is away started it), radio_was_on, tapped (something tapped started
or joined it), held (a wake in the file browser holds it for a while) }:
"turn_off" for Wi-Fi a sync while away turned on, putting back KOReader's
note of whether Wi-Fi was on; "release" for held Wi-Fi something tapped
joined, which stays on for good, and is no longer held; "restore_note" for
one that connected Wi-Fi that was already on, or that's held, which stays
on, so KOReader doesn't
start bringing Wi-Fi back at every wake; or nil, leaving Wi-Fi on with the
note KOReader's own turn-on sets, as for anything tapped, so Restore Wi-Fi
connection on resume brings it back after sleep.
]]
function Wifi.afterConnected(opts)
    if opts.held and opts.tapped then return "release" end
    if not opts.owned or not opts.away or opts.tapped then return nil end
    return (opts.radio_was_on or opts.held) and "restore_note" or "turn_off"
end

--[[--
holds reports whether Wi-Fi a sync is getting online on is held once the
sync is done, from opts { hold (the sync asks for it: a wake in the file
browser), context, action (what plan chose), radio_was_on }: only Wi-Fi a
sync while away turns on from off. KOReader's own connection, Wi-Fi that's
already up, and Wi-Fi that was on before aren't the plugin's to turn off.
]]
function Wifi.holds(opts)
    return opts.hold and opts.context == "away" and opts.action ~= "wait" and opts.action ~= "run"
        and not opts.radio_was_on and true or false
end

-- koreaderRestores reports whether KOReader's own Restore Wi-Fi connection
-- on resume is bringing Wi-Fi back at a wake, or is about to.
function Wifi.koreaderRestores(facts)
    if facts.koreader_reconnecting then return true end
    return facts.restore and facts.was_on and facts.auto_restore and true or false
end

local function offline(facts, overrides)
    local out = {}
    for key, value in pairs(facts) do out[key] = value end
    out.online, out.koreader_reconnecting, out.held = false, false, false
    for key, value in pairs(overrides or {}) do out[key] = value end
    return out
end

-- turnsOnByItself reports whether a sync in facts' context could turn Wi-Fi
-- on, were it off: whether the plan would.
function Wifi.turnsOnByItself(facts)
    return Wifi.plan(offline(facts)) ~= nil
end

-- note is why a setting that syncs while away can't turn Wi-Fi on, or nil
-- when it can: "asks" when KOReader's Turn on would let it, "cannot" when
-- nothing would.
function Wifi.note(facts)
    if Wifi.turnsOnByItself(facts) then return nil end
    return Wifi.plan(offline(facts, { turn_on = true })) and "asks" or "cannot"
end

return Wifi
