-- Deciding what to do with a position pulled from a server.
local Positions = require("shisho/positions")

local function remote(fields)
    local r = { progress = "/body/p[50]", percentage = 0.5, timestamp = 2000, source = "Shisho web reader", own = false }
    for k, v in pairs(fields or {}) do r[k] = v end
    return r
end

local here = { progress = "/body/p[10]", percentage = 0.1, at = 1000 }

return {
    ["a newer position prompts by default"] = function()
        assert_eq(Positions.decide(remote(), here, {}), "prompt")
        assert_eq(select(2, Positions.decide(remote(), here, {})), "newer")
    end,

    ["an older position is ignored by default"] = function()
        assert_eq(Positions.decide(remote{ timestamp = 500 }, here, {}), "ignore")
        assert_eq(select(2, Positions.decide(remote{ timestamp = 500 }, here, {})), "older")
    end,

    ["the settings choose for each direction"] = function()
        local settings = { newer = "jump", older = "prompt" }
        assert_eq(Positions.decide(remote(), here, settings), "jump")
        assert_eq(Positions.decide(remote{ timestamp = 500 }, here, settings), "prompt")
        assert_eq(Positions.decide(remote(), here, { newer = "ignore" }), "ignore")
    end,

    ["a book never read here takes any position as newer"] = function()
        assert_eq(Positions.decide(remote{ timestamp = 1 }, { progress = "/body/p[1]", percentage = 0 }, {}), "prompt")
    end,

    ["pages turned while a check was under way turn a jump into a question"] = function()
        local moved = { progress = here.progress, percentage = here.percentage, at = here.at, moved = true }
        assert_eq(Positions.decide(remote(), moved, { newer = "jump" }), "prompt", "nothing moves under the reader")
        assert_eq(Positions.decide(remote(), moved, {}), "prompt", "Ask still asks")
        assert_eq(Positions.decide(remote(), moved, { newer = "ignore" }), "ignore")
        assert_eq(Positions.decide(remote{ timestamp = 500 }, moved, { older = "jump" }), "prompt")
        assert_eq(Positions.decide(remote{ timestamp = 500 }, moved, {}), "ignore", "an older place is still ignored")
    end,

    ["a jump asks instead while this device's own place hasn't gone out"] = function()
        assert_eq(Positions.afterSync("jump", true), "prompt", "going there would replace it before it's sent")
        assert_eq(Positions.afterSync("jump", false), "jump")
        assert_eq(Positions.afterSync("prompt", true), "prompt")
    end,

    ["the device's own position and the current place are ignored"] = function()
        assert_eq(Positions.decide(remote{ own = true }, here, { newer = "jump" }), "ignore")
        assert_eq(Positions.decide(remote{ progress = here.progress }, here, { newer = "jump" }), "ignore")
        assert_eq(Positions.decide(nil, here, {}), "ignore")
    end,

    ["a place on the page showing is where the reader is"] = function()
        -- Another reader's place, as the Shisho app's page, measured to a
        -- different percentage but on this page.
        local showing = { progress = here.progress, percentage = here.percentage, at = here.at, showing = true }
        assert_eq(Positions.decide(remote{ percentage = 0.13 }, showing, { newer = "jump" }), "ignore")
        assert_eq(Positions.decide(remote{ percentage = 0.13 }, here, { newer = "jump" }), "jump", "another page")
    end,

    ["a place elsewhere is offered whatever its percentage"] = function()
        -- Another reader measures its percentage its own way, so a place off
        -- this page can come with this device's percentage.
        assert_eq(Positions.decide(remote{ percentage = here.percentage }, here, { newer = "jump" }), "jump")
    end,

    ["of several servers' positions, the newest wins"] = function()
        local best = Positions.newest({ remote{ timestamp = 10, source = "a" }, remote{ timestamp = 30, source = "b" }, remote{ timestamp = 20 } })
        assert_eq(best.source, "b")
        assert_eq(Positions.newest({}), nil)
    end,

    ["this device's instant is its latest of the journal's and the last page turn"] = function()
        assert_eq(Positions.localInstant(nil, nil), nil)
        assert_eq(Positions.localInstant(1000, nil), 1000)
        assert_eq(Positions.localInstant(nil, 1200), 1200)
        assert_eq(Positions.localInstant(1000, 1200), 1200)
        assert_eq(Positions.localInstant(1500, 1200), 1500)
    end,

    ["settings default to prompting for newer and ignoring older"] = function()
        assert_eq(Positions.settings(nil), { newer = "prompt", older = "ignore" })
        assert_eq(Positions.settings({ newer = "jump", sync_on_sleep = true }), { newer = "jump", older = "ignore" })
    end,

    ["a percentage-only position from a linked copy is offered by its percentage"] = function()
        local linked = remote{ progress = nil, percentage = 0.4 }
        linked.progress = nil
        assert_eq(Positions.decide(linked, here, {}), "prompt")
        assert_eq(Positions.decide(remote{ percentage = 0.1 }, { percentage = 0.1, at = 1000 }, {}), "ignore", "the same place")
        local nothing = remote{}
        nothing.progress, nothing.percentage = nil, nil
        assert_eq(Positions.decide(nothing, here, {}), "ignore")
    end,
}
