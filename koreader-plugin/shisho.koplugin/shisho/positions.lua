--[[--
What to do with a position pulled from a server (ADR 0016): go there, ask
first, or leave it, by whether it's newer than this device's own place and
the person's settings, which default to asking about newer positions and
ignoring older ones, as KOReader's progress sync does. No UI.
]]
local Positions = {}

local ACTIONS = { prompt = true, jump = true, ignore = true }

-- settings reads the plugin's position settings with their defaults.
function Positions.settings(saved)
    saved = type(saved) == "table" and saved or {}
    return {
        newer = ACTIONS[saved.newer] and saved.newer or "prompt",
        older = ACTIONS[saved.older] and saved.older or "ignore",
    }
end

local function samePercent(a, b)
    return type(a) == "number" and type(b) == "number" and math.floor(a * 10000 + 0.5) == math.floor(b * 10000 + 0.5)
end

--[[--
decide returns "prompt", "jump", or "ignore" for remote, a pulled position
{ progress, percentage, timestamp, source, own }, given here, this device's
place { progress, percentage, at, moved, showing } where at is when it was
last somewhere new in the book (nil if never), for a check on waking or
opening a book as of when that check began, moved says pages were turned
while it was under way, and showing says remote's place is on the page
showing, and the saved settings. A place on the page showing is where the
reader is, however differently the other reader measures how far through
the book it is, as the Shisho app saves its page from its top. A place
pulled after pages were turned is asked about rather than gone to, so
nothing moves under the reader. Its second result is "newer" or "older". A
position with no progress is a percentage only, from a copy a user linked
(ADR 0017), and is gone to by its percentage.
]]
function Positions.decide(remote, here, saved)
    if type(remote) ~= "table" or remote.own or (not remote.progress and type(remote.percentage) ~= "number") then
        return "ignore"
    end
    here = here or {}
    -- Two places with locators are compared by where they are, since
    -- another reader measures its percentage its own way.
    if remote.progress and here.progress then
        if remote.progress == here.progress or here.showing then return "ignore" end
    elseif samePercent(remote.percentage, here.percentage) then
        return "ignore"
    end
    local settings = Positions.settings(saved)
    local newer = here.at == nil or (tonumber(remote.timestamp) or 0) > here.at
    local action = newer and settings.newer or settings.older
    if here.moved and action == "jump" then action = "prompt" end
    return action, newer and "newer" or "older"
end

-- afterSync is what to do with action, decided before a sync, once it's run:
-- a jump asks instead while this device's own place in the book hasn't gone
-- out (unsent), as when the sync failed, since going there would replace it
-- before it's sent.
function Positions.afterSync(action, unsent)
    if action == "jump" and unsent then return "prompt" end
    return action
end

-- localInstant is when this device was last somewhere new in a book: the
-- later of the journal's last position (journal_at) and a page turn not yet
-- journaled (last_page_turn). Nil when neither is known.
function Positions.localInstant(journal_at, last_page_turn)
    if journal_at and last_page_turn then
        return math.max(journal_at, last_page_turn)
    end
    return journal_at or last_page_turn
end

-- newest is the latest of several servers' positions for one book.
function Positions.newest(list)
    local best
    for __, position in ipairs(list or {}) do
        if not best or (tonumber(position.timestamp) or 0) > (tonumber(best.timestamp) or 0) then
            best = position
        end
    end
    return best
end

return Positions
