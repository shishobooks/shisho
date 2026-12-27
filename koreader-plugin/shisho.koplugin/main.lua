--[[--
The KOReader plugin for Shisho (ADR 0016). This file is the thin layer:
KOReader's events, menus, dialogs, Wi-Fi, and calls to the server. Decisions
live in the shisho/ modules, which have no UI and are unit tested.

It signs in to Shisho servers, adds their catalogs to KOReader's OPDS
catalog list, keeps itself up to date from them, syncs reading time from
KOReader's statistics and positions to each of them, and syncs each book's
status and Rating both ways. On first sign-in to a server, it can send the
reading history KOReader recorded before.
]]
local Client = require("shisho/client")
local ConfirmBox = require("ui/widget/confirmbox")
local DataStorage = require("datastorage")
local DateTimeWidget = require("ui/widget/datetimewidget")
local Daily = require("shisho/daily")
local Device = require("device")
local Dispatcher = require("dispatcher")
local DocSettings = require("docsettings")
local Event = require("ui/event")
local Files = require("shisho/files")
local HashIndex = require("shisho/hashindex")
local History = require("shisho/history")
local InfoMessage = require("ui/widget/infomessage")
local Installer = require("shisho/installer")
local Journal = require("shisho/journal")
local LuaSettings = require("luasettings")
local Math = require("optmath")
local MultiInputDialog = require("ui/widget/multiinputdialog")
local NetworkMgr = require("ui/network/manager")
local Opds = require("shisho/opds")
local Positions = require("shisho/positions")
local Recognition = require("shisho/recognition")
local Responses = require("shisho/responses")
local Stamps = require("shisho/stamps")
local State = require("shisho/state")
local Statistics = require("shisho/statistics")
local Summaries = require("shisho/summaries")
local Sync = require("shisho/sync")
local UIManager = require("ui/uimanager")
local Urls = require("shisho/urls")
local Versions = require("shisho/versions")
local WidgetContainer = require("ui/widget/container/widgetcontainer")
local Wifi = require("shisho/wifi")
local lfs = require("libs/libkoreader-lfs")
local logger = require("logger")
local util = require("util")
local ffiUtil = require("ffi/util")
local T = ffiUtil.template
local _ = require("gettext")
local N_ = _.ngettext

-- KOReader lists a menu item it has no place for after More tools, which on
-- an e-reader is usually the Tools tab's second page. So the plugin adds
-- itself to the top of Tools in both menus' order before either is built.
for __, module in ipairs({ "ui/elements/filemanager_menu_order", "ui/elements/reader_menu_order" }) do
    local ok, order = pcall(require, module)
    if ok and type(order) == "table" and type(order.tools) == "table" then
        local listed = false
        for __, id in ipairs(order.tools) do
            if id == "shisho" then listed = true end
        end
        if not listed then
            table.insert(order.tools, 1, "shisho")
        end
    end
end

local NONE_ENABLED = _("No Shisho server is enabled. Turn one on with Enabled under it in the Shisho menu.")
local UNREACHED = _("Couldn't reach Shisho to check for a newer place.")

--[[--
shared is what outlives one file browser or reader, since opening a book
closes the file browser and its plugin, and closing the book does the same
to the reader's. KOReader loads this file once, so every plugin it makes
shares it: background_until, when a sync while away turned Wi-Fi on a moment
ago (markBackground); window, Wi-Fi a wake in the file browser turned on and
holds for a book opened soon after (openWindow); reconnect, how the last
background reconnect went (watchReconnect); and place_box, the question about
a pulled place left asking (pullOpenBook).
]]
local shared = {}

-- managerHas reports whether KOReader's network manager has every function
-- named, as parts of it that aren't documented calls may change.
local function managerHas(...)
    for __, name in ipairs({ ... }) do
        if type(NetworkMgr[name]) ~= "function" then return false end
    end
    return true
end

-- deviceHas reports whether the device says it has name.
local function deviceHas(name)
    return type(Device[name]) == "function" and Device[name](Device) and true or false
end

--[[
On a Kobo and a Cervantes, the background reconnect is a script. It turns the
radio on with a second one, waits for a network, and turns the radio off with
a third when it finds none, up to 20 seconds after it began. The brackets in
these patterns keep pkill from matching the shell that runs it.
]]
local function reconnectIsScript()
    return deviceHas("hasWifiRestore") and not deviceHas("isKindle")
end

local function scriptMatches(signal, pattern)
    return os.execute(('pkill %s -f "%s" 2>/dev/null'):format(signal, pattern)) == 0
end

-- newReconnect is a background reconnect that begins now, for
-- shared.reconnect (watchReconnect).
local function newReconnect()
    return { began = os.time(), looks = 0 }
end

-- radioSwitching reports whether a script is turning the radio on or off.
local function radioSwitching()
    return reconnectIsScript() and scriptMatches("-0", "[a]ble-wifi.sh")
end

-- scriptWithoutWifi is what the background reconnect's script is doing while
-- Wi-Fi is off: "waiting" for a network, or "done". It's nil while the radio
-- is being turned on or off.
local function scriptWithoutWifi()
    if radioSwitching() then return nil end
    return scriptMatches("-0", "[r]estore-wifi-async.sh") and "waiting" or "done"
end

--[[--
stopLeftoverReconnects stops a background reconnect still running from before,
which would otherwise turn Wi-Fi off once it gives up, under whatever
connected since. KOReader means to stop it when it turns Wi-Fi off, but names
the script without -f, and BusyBox's pkill then looks for it in the shell's
name, not the script's. With wait, it also waits, up to 5 seconds, for a
script turning the radio on or off, since two at once can crash the radio's
driver, and returns whether that's done.
]]
local function stopLeftoverReconnects(wait)
    if not reconnectIsScript() then return true end
    scriptMatches("-TERM", "[r]estore-wifi-async.sh")
    for __ = 1, wait and 20 or 0 do
        if not radioSwitching() then return true end
        ffiUtil.usleep(250 * 1000)
    end
    return not wait or not radioSwitching()
end

-- txPackets is how many packets the device has sent over Wi-Fi, as
-- KOReader's own check before turning idle Wi-Fi off counts them, or nil
-- where it can't tell.
local function txPackets()
    local ok, listener = pcall(require, "ui/network/networklistener")
    if not ok or type(listener) ~= "table" or type(listener._getTxPackets) ~= "function" then return nil end
    local read, packets = pcall(listener._getTxPackets, listener)
    return read and tonumber(packets) or nil
end

-- restoreWifiWasOn puts KOReader's note of whether Wi-Fi was on back as
-- was_on had it.
local function restoreWifiWasOn(was_on)
    if was_on.setting then
        G_reader_settings:makeTrue("wifi_was_on")
    else
        G_reader_settings:makeFalse("wifi_was_on")
    end
    NetworkMgr.wifi_was_on = was_on.manager
end

-- turnWifiOff turns off Wi-Fi a sync while away turned on, and puts back
-- KOReader's note of whether Wi-Fi was on as it was before, so someone who
-- keeps Wi-Fi off doesn't find it turned on at every wake afterwards.
local function turnWifiOff(was_on)
    NetworkMgr:disableWifi(function() restoreWifiWasOn(was_on) end)
    restoreWifiWasOn(was_on)
end

-- endWindow ends the window Wi-Fi a wake in the file browser turned on is
-- held for, at event (Sync.windowAction).
local function endWindow(event)
    local window = shared.window
    if not window then return end
    shared.window = nil
    UIManager:unschedule(window.task)
    local action = Sync.windowAction(event, NetworkMgr:isWifiOn() and true or false,
        window.used or Sync.usedMeanwhile(window.tx, txPackets()))
    if action == "turn_off" then
        turnWifiOff(window.was_on)
    elseif action == "end" then
        restoreWifiWasOn(window.was_on)
    end
end

-- checkWindowUse notes, before the plugin syncs over held Wi-Fi, whether
-- something else used it since the plugin last did (Sync.usedMeanwhile), so
-- the plugin's own sync isn't mistaken for it, and once used, it stays so.
local function checkWindowUse()
    local window = shared.window
    if window and Sync.usedMeanwhile(window.tx, txPackets()) then window.used = true end
end

-- noteWindowUse marks where the plugin's own use of held Wi-Fi ends, so only
-- what else uses it after counts.
local function noteWindowUse()
    if shared.window then shared.window.tx = txPackets() end
end

-- closePlaceBox closes a question about a pulled place still asking, as a
-- newer check supersedes it or its reader closes.
local function closePlaceBox()
    if shared.place_box then
        UIManager:close(shared.place_box)
        shared.place_box = nil
    end
end

local Shisho = WidgetContainer:extend{
    name = "shisho",
    is_doc_only = false,
    state_file = DataStorage:getSettingsDir() .. "/shisho.lua",
    summaries_file = DataStorage:getSettingsDir() .. "/shisho_summaries.lua",
    hashes_file = DataStorage:getSettingsDir() .. "/shisho_hashes.lua",
    recognition_file = DataStorage:getSettingsDir() .. "/shisho_recognition.lua",
}

function Shisho:init()
    self.stamps = Stamps.load(self.path)
    self.state = State.open(self.state_file)
    self.journal = Journal.new(self.state)
    self.summaries = Summaries.open(self.summaries_file)
    self.hashes = HashIndex.open(self.hashes_file)
    self.recognition = Recognition.open(self.recognition_file)
    self:scheduleDaily()
    self:onDispatcherRegisterActions()
    self.ui.menu:registerToMainMenu(self)

    -- A zip from a Device's page signs itself in on first launch. Once its
    -- code has expired, sign-in opens with its server filled in.
    local action = self:pairingAction()
    if action == "ask" then
        UIManager:nextTick(function()
            self:markPairingHandled()
            self:showSignIn(self.stamps.pairing.server_url, _("This plugin's pairing code has expired. Press Pair on the Device's page in Shisho and enter the new code."))
        end)
    elseif action == "sign_in" and NetworkMgr:isOnline() then
        UIManager:nextTick(function() self:pairFromZip() end)
    end

    -- A sign-in whose question about history went unanswered, as when
    -- KOReader closed first, asks again.
    local waiting = History.waiting(self.state:servers())
    if waiting then
        UIManager:nextTick(function() self:askHistory(waiting) end)
    end
end

-- Shisho: Sync now is one of KOReader's gesture actions, in the reader and
-- the file browser alike.
function Shisho:onDispatcherRegisterActions()
    Dispatcher:registerAction("shisho_sync_now", {
        category = "none",
        event = "ShishoSyncNow",
        title = _("Shisho: Sync now"),
        general = true,
    })
end

function Shisho:onShishoSyncNow()
    self:syncNow()
    return true
end

function Shisho:installed()
    return {
        version = self.stamps.version,
        hash = self.stamps.hash,
        installed_from = self.state:get("installed_from"),
    }
end

function Shisho:client(server)
    return Client.new(server.url, self.stamps.version, server.username, server.credential)
end

function Shisho:notify(text, timeout)
    UIManager:show(InfoMessage:new{ text = text, timeout = timeout })
end

-- Pairing from the zip --------------------------------------------------

function Shisho:pairingAction()
    local pairing = self.stamps.pairing
    local signed_in = pairing and self.state:find(pairing.server_url) ~= nil
    return Stamps.pairingState(pairing, self.state:get("pairing_handled"), signed_in, os.time())
end

function Shisho:markPairingHandled()
    self.state:set("pairing_handled", self.stamps.pairing.short_code or true)
    self.state:flush()
end

function Shisho:pairFromZip()
    if self:pairingAction() ~= "sign_in" then return end
    local pairing = self.stamps.pairing
    local ok, outcome, message = self:signInWithCode(pairing.server_url, pairing.short_code)
    if outcome == "unreachable" then
        -- Try again the next time Wi-Fi comes on.
        return
    end
    self:markPairingHandled()
    if ok then
        -- A zip from a Device's page was installed from its server.
        self.state:set("installed_from", Urls.normalize(pairing.server_url))
        self.state:flush()
    else
        self:showSignIn(pairing.server_url, message)
    end
end

-- Signing in --------------------------------------------------------------

-- signedIn records a sign-in, adds the server's catalog to KOReader's OPDS
-- list, and tells the user.
function Shisho:signedIn(url, answer, username, credential, status, headers)
    -- A server signed in to for the first time takes reading from now on,
    -- so the pages of a book open now count as before it.
    if self:statisticsEnabled() then self:flushStatistics() end
    local server, other_device, first = self.state:signIn{
        stats_cursor = Statistics.currentCursor(self:statisticsPath()),
        url = url,
        username = username,
        credential = credential,
        device_id = answer.device_id,
        device_name = answer.device_name,
        info = answer.server,
    }
    -- What the server offers comes with the sign-in, so a server signed in
    -- to again, maybe upgraded meanwhile, isn't judged by its old list.
    Responses.note(server, status, answer, headers)
    if other_device then
        -- Another Device's statuses and Ratings, and what it held, say
        -- nothing about this one's.
        self.summaries:remove(server.url)
        self.summaries:flush()
        self.recognition:remove(server.url)
        self.recognition:flush()
    end
    -- A zip from this server's Device page was installed from it, however
    -- the sign-in went once its code expired.
    local pairing = self.stamps.pairing
    if not self.state:get("installed_from") and pairing and Urls.same(pairing.server_url, server.url) then
        self.state:set("installed_from", server.url)
    end
    History.signIn(server, History.setting(self.state:get("settings")), first)
    self.state:flush()
    self:scheduleDaily()
    local signed_in = T(_("Signed in to %1 as %2."), Urls.label(server.url), server.device_name or username)
    if self:writeCatalog(server) then
        signed_in = signed_in .. " " .. _("Its catalog is in KOReader's OPDS catalog list, under Search.")
    end
    self:notify(signed_in, 4)
    if server.asking_history then
        self:askHistory(server)
    elseif first then
        -- The setting answered, as the person would have.
        self:historyDecided()
    end
    return server
end

-- sendHistoryLater asks whether to send server the reading history KOReader
-- recorded, for a server that wasn't sent it at sign-in, and sends it at
-- once, turning Wi-Fi on if needed, as Sync now does.
function Shisho:sendHistoryLater(server)
    UIManager:show(ConfirmBox:new{
        text = T(_("Send your existing KOReader reading history to %1?\n\nShisho then shows the reading time KOReader recorded, on the days it happened, and your books' statuses and stars from KOReader, where it has none. Reading time that already synced since you signed in isn't added again."), Urls.label(server.url)),
        ok_text = _("Send history"),
        ok_callback = function()
            if not self.state:find(server.url) or not History.sendable(server) then return end
            History.accept(server)
            self.state:flush()
            self:goOnline("tapped", function() self:syncAll(true) end)
        end,
    })
end

-- sendHistoryAgain asks whether to send server its reading history again,
-- and sends it at once, turning Wi-Fi on if needed, as Sync now does.
function Shisho:sendHistoryAgain(server)
    UIManager:show(ConfirmBox:new{
        text = T(_("Send your whole KOReader reading history to %1 again?\n\nShisho takes in only what it doesn't already have, such as the reading history of a book you restored on the Device's page. Nothing is counted twice, and books you linked stay linked."), Urls.label(server.url)),
        ok_text = _("Send again"),
        ok_callback = function()
            if not self.state:find(server.url) or not History.resendable(server) then return end
            History.resend(server)
            self.state:flush()
            self:goOnline("tapped", function() self:syncAll(true) end)
        end,
    })
end

-- historyDecided follows a decision about sending history: it asks about the
-- next server still waiting, if any, and once none is, syncs when online, so
-- history the person chose to send goes at once.
function Shisho:historyDecided()
    local waiting = History.waiting(self.state:servers())
    if waiting then
        UIManager:nextTick(function() self:askHistory(waiting) end)
    elseif NetworkMgr:isOnline() then
        UIManager:nextTick(function() self:syncAll(true) end)
    end
end

-- askHistory asks whether to send server the reading history KOReader
-- recorded before signing in to it (shisho/history). Saying no sends only
-- reading from sign-in on (historyDecided follows).
function Shisho:askHistory(server)
    local function answer(send)
        if not self.state:find(server.url) then return end
        History.answer(server, send)
        self.state:flush()
        self:historyDecided()
    end
    UIManager:show(ConfirmBox:new{
        text = T(_("Send your existing KOReader reading history to %1?\n\nShisho then shows the reading time KOReader recorded, on the days it happened, and your books' statuses and stars from KOReader. Otherwise only what you read from now on is sent."), Urls.label(server.url)),
        ok_text = _("Send history"),
        cancel_text = _("Don't send"),
        -- Tapping outside it isn't an answer.
        dismissable = false,
        ok_callback = function() answer(true) end,
        cancel_callback = function() answer(false) end,
    })
end

-- trySignIn calls request with each URL what the person typed may mean, and
-- stops at the first that answers. Returns the URL, the outcome, and the
-- answer, its status, and its headers.
local function trySignIn(typed, request)
    local url, outcome, status, body, headers
    for __, candidate in ipairs(Urls.candidates(typed)) do
        url = candidate
        status, body, headers = request(candidate)
        outcome = Responses.classify(status, body)
        if outcome ~= "unreachable" then break end
    end
    return url, outcome, body, status, headers
end

-- signInWithCode exchanges a Device short code for the Device's sign-in.
-- Returns ok, the outcome, and a message for the user.
function Shisho:signInWithCode(url, code)
    if not Urls.normalize(url) or not code or code == "" then
        return false, "error", _("Enter the server's URL and the pairing code.")
    end
    local server_url, outcome, body, status, headers = trySignIn(url, function(candidate)
        return Client.new(candidate, self.stamps.version):pair(code)
    end)
    if outcome ~= "ok" then
        return false, outcome, Responses.message(outcome, body)
    end
    self:signedIn(server_url, body, body.username, body.credential, status, headers)
    return true, outcome
end

-- signInWithPassword signs in with a username and the Device's password.
function Shisho:signInWithPassword(url, username, password)
    if not Urls.normalize(url) or not username or username == "" or not password or password == "" then
        return false, "error", _("Enter the server's URL, your username, and the Device's password.")
    end
    local server_url, outcome, body, status, headers = trySignIn(url, function(candidate)
        return Client.new(candidate, self.stamps.version, username, password):status()
    end)
    if outcome ~= "ok" then
        return false, outcome, Responses.message(outcome, body)
    end
    self:signedIn(server_url, body, username, password, status, headers)
    return true, outcome
end

function Shisho:showSignIn(url, message)
    local dialog
    dialog = MultiInputDialog:new{
        title = _("Sign in to Shisho"),
        description = message,
        fields = {
            { description = _("Server URL"), text = url or "", hint = "https://books.example.com" },
            { description = _("Pairing code"), text = "", hint = _("From Pair on the Device's page") },
        },
        buttons = {{
            {
                text = _("Cancel"),
                id = "close",
                callback = function() UIManager:close(dialog) end,
            },
            {
                text = _("Use password"),
                callback = function()
                    local fields = dialog:getFields()
                    UIManager:close(dialog)
                    self:showPasswordSignIn(fields[1])
                end,
            },
            {
                text = _("Sign in"),
                is_enter_default = true,
                callback = function()
                    local fields = dialog:getFields()
                    UIManager:close(dialog)
                    self:goOnline("tapped", function()
                        local ok, _outcome, err = self:signInWithCode(fields[1], fields[2])
                        if not ok then self:showSignIn(fields[1], err) end
                    end)
                end,
            },
        }},
    }
    dialog.shisho_prefilled_url = url
    self.sign_in_dialog = dialog
    UIManager:show(dialog)
    dialog:onShowKeyboard()
end

function Shisho:showPasswordSignIn(url, message)
    local dialog
    dialog = MultiInputDialog:new{
        title = _("Sign in to Shisho"),
        description = message or _("Use your Shisho username and the password shown on the Device's page."),
        fields = {
            { description = _("Server URL"), text = url or "", hint = "https://books.example.com" },
            { description = _("Username"), text = "" },
            { description = _("Device password"), text = "", text_type = "password" },
        },
        buttons = {{
            {
                text = _("Cancel"),
                id = "close",
                callback = function() UIManager:close(dialog) end,
            },
            {
                text = _("Sign in"),
                is_enter_default = true,
                callback = function()
                    local fields = dialog:getFields()
                    UIManager:close(dialog)
                    self:goOnline("tapped", function()
                        local ok, _outcome, err = self:signInWithPassword(fields[1], fields[2], fields[3])
                        if not ok then self:showPasswordSignIn(fields[1], err) end
                    end)
                end,
            },
        }},
    }
    self.sign_in_dialog = dialog
    UIManager:show(dialog)
    dialog:onShowKeyboard()
end

-- The OPDS catalog list -----------------------------------------------------

-- writeCatalog adds the server's catalog to KOReader's OPDS list, or updates
-- the entry already there for its URL. Returns "added", "updated", or nil when
-- there's no list to add it to. The list is the OPDS plugin's own: while that
-- plugin is loaded it holds the list in memory and saves that copy over the
-- file, so the entry goes into its copy. Before KOReader v2026.07 it read the
-- list as it started and had no loadSettings.
function Shisho:writeCatalog(server)
    local entry = {
        title = T(_("Shisho (%1)"), Urls.label(server.url)),
        url = Opds.catalogURL(server.url),
        username = server.username,
        password = server.credential,
    }
    local opds = self.ui and self.ui.opds
    if opds and opds.loadSettings then opds:loadSettings() end
    if opds and type(opds.servers) == "table" and opds.onFlushSettings then
        local __, added = Opds.upsert(opds.servers, entry)
        opds.updated = true
        opds:onFlushSettings()
        return added and "added" or "updated"
    end
    -- Before KOReader v2025.04, the list was KOReader's opds_servers setting,
    -- which the OPDS plugin reads into memory, defaults and all, as it loads.
    -- KOReader moves it to the OPDS plugin's file and deletes it on upgrade.
    local legacy = G_reader_settings:readSetting("opds_servers")
    if type(legacy) == "table" then
        local __, added = Opds.upsert(legacy, entry)
        G_reader_settings:flush()
        return added and "added" or "updated"
    end
    -- With the OPDS plugin off, its list is changed only once it exists:
    -- writing one now would replace the catalogs KOReader starts it with.
    local settings = LuaSettings:open(DataStorage:getSettingsDir() .. "/opds.lua")
    local servers = settings:readSetting("servers")
    if type(servers) ~= "table" then
        logger.info("Shisho: KOReader's OPDS catalog list doesn't exist yet; not adding", entry.url)
        return nil
    end
    local __, added = Opds.upsert(servers, entry)
    settings:saveSetting("servers", servers)
    settings:flush()
    return added and "added" or "updated"
end

-- addCatalog adds server's catalog to KOReader's OPDS list from the menu, and
-- says what it did.
function Shisho:addCatalog(server)
    local label = Urls.label(server.url)
    -- A catalog entry with the rejected password would fail to sign in too.
    if server.needs_login then
        self:notify(T(_("%1 no longer takes this Device's sign-in, so its catalog couldn't sign in either. Use Sign in again, which also adds the catalog."), label))
        return
    end
    local written = self:writeCatalog(server)
    if written == "added" then
        self:notify(T(_("Added %1 to KOReader's OPDS catalog list, signed in as this Device."), label), 3)
    elseif written == "updated" then
        self:notify(T(_("%1 is already in KOReader's OPDS catalog list. Its entry now signs in as this Device."), label), 3)
    else
        self:notify(_("KOReader's OPDS catalog list isn't there to add to. Turn on the OPDS catalog plugin under Plugin management in KOReader's settings, restart KOReader, and try again."))
    end
end

-- Checking in and updating --------------------------------------------------

-- checkIn asks every signed-in server about itself, noting which need a new
-- sign-in or a newer plugin. In the background it gives up on a server
-- quickly. It returns the servers it couldn't check, with what to say about
-- each, since what they offer is only what they said last time.
function Shisho:checkIn(background)
    local unchecked = {}
    for __, server in ipairs(self.state:enabledServers()) do
        local client = Client.new(server.url, self.stamps.version, server.username, server.credential,
            background and Client.BACKGROUND or nil)
        local status, body, headers = client:status()
        local outcome = Responses.checkIn(server, status, body, headers)
        -- One that needs a new sign-in says so on its own.
        if Responses.unchecked(outcome) and not server.needs_login then
            table.insert(unchecked, { server = server, outcome = outcome })
        end
    end
    self.state:flush()
    return unchecked
end

-- checkForUpdate offers an update when a server has one for every server
-- signed in. Before any sign-in there's nothing to check.
function Shisho:checkForUpdate(interactive)
    -- Check for plugin update can turn Wi-Fi on and run before a paired
    -- zip's own sign-in, which waits for Wi-Fi's event, so it signs in first.
    local dialog_before = self.sign_in_dialog
    if self:pairingAction() == "sign_in" then
        self:pairFromZip()
    end
    if #self.state:servers() == 0 then
        -- A failed sign-in from the zip already opened sign-in.
        if interactive and self.sign_in_dialog == dialog_before then
            self:showSignIn(self.stamps.pairing and self.stamps.pairing.server_url or "",
                _("Sign in to a Shisho server to check for plugin updates."))
        end
        return nil
    end
    if #self.state:enabledServers() == 0 then
        if interactive then self:notify(NONE_ENABLED) end
        return nil
    end
    self.checked_at = os.time()
    local unchecked = self:checkIn(not interactive)
    local unanswered = {}
    for __, item in ipairs(unchecked) do unanswered[item.server.url] = true end
    -- Checking yourself also offers another server's build of this version.
    local offer, blocked = Versions.offer(self:installed(), self.state:enabledServers(),
        { any_build = interactive, unanswered = unanswered })
    self.offer = offer
    -- A server that didn't answer, or that needs a new sign-in, offers
    -- nothing, so the plugin can't be called up to date.
    local lines = {}
    for __, item in ipairs(unchecked) do
        local label = Urls.label(item.server.url)
        if item.outcome == "unreachable" then
            table.insert(lines, T(_("Couldn't reach %1 to check for plugin updates."), label))
        else
            table.insert(lines, T(_("Couldn't check %1 for plugin updates. Try again later."), label))
        end
    end
    local signed_out = {}
    for __, server in ipairs(self.state:enabledServers()) do
        if server.needs_login then table.insert(signed_out, Urls.label(server.url)) end
    end
    if #signed_out > 0 then
        table.insert(lines, T(_("Sign in again to %1 to check it for plugin updates."), table.concat(signed_out, ", ")))
    end
    -- An offer declined once isn't pressed again until something newer
    -- comes along, or the person checks themselves.
    if offer and not interactive and offer.hash == self.state:get("declined_offer") then
        return offer, blocked
    end
    if offer then
        local text = T(_("Shisho KOReader plugin %1 is available from %2. Install it and restart KOReader?"), offer.version, Urls.label(offer.server))
        if Versions.compare(offer.version, self.stamps.version) == 0 then
            text = T(_("A new build of the Shisho KOReader plugin %1 is available from %2. Install it and restart KOReader?"), offer.version, Urls.label(offer.server))
        end
        if interactive and #lines > 0 then text = text .. "\n\n" .. table.concat(lines, "\n") end
        UIManager:show(ConfirmBox:new{
            text = text,
            ok_text = _("Install"),
            ok_callback = function()
                self:goOnline("tapped", function() self:installFrom(offer.server) end)
            end,
            cancel_callback = function()
                self.state:set("declined_offer", offer.hash)
                self.state:flush()
            end,
        })
    elseif interactive then
        if blocked then
            table.insert(lines, 1, T(_("Plugin %1 from %2 doesn't work with %3. Upgrade Shisho on %3 first."), blocked.version, Urls.label(blocked.server), Urls.label(blocked.upgrade)))
        end
        if #lines > 0 then
            self:notify(table.concat(lines, "\n"))
        else
            self:notify(_("The Shisho KOReader plugin is up to date."), 3)
        end
    end
    return offer, blocked
end

-- installFrom installs the plugin the server at url serves, makes it the
-- server the plugin was installed from, and asks KOReader to restart.
function Shisho:installFrom(url)
    local choice = Versions.choose(self.state:servers(), url)
    if not choice then
        return false, _("Not signed in to that server.")
    end
    local server = self.state:find(choice.server)
    local zip = DataStorage:getDataDir() .. "/cache/shisho-plugin.zip"
    require("util").makePath(DataStorage:getDataDir() .. "/cache")
    local status, download_err = self:client(server):download(zip)
    if status ~= 200 then
        local message = download_err and T(_("Couldn't save the plugin: %1"), tostring(download_err))
            or Responses.message(Responses.classify(status), nil, server.info)
        self:notify(message)
        return false, message
    end
    local ok, err = Installer.install(zip, self.path)
    os.remove(zip)
    if not ok then
        logger.warn("Shisho: installing the plugin failed:", err)
        local message = T(_("Couldn't install the plugin: %1"), tostring(err))
        self:notify(message)
        return false, message
    end
    self.state:set("installed_from", server.url)
    self.state:flush()
    -- Until KOReader restarts, the old plugin runs and would offer the
    -- build just installed again.
    self.awaiting_restart = true
    UIManager:askForRestart(_("The Shisho KOReader plugin is updated. Restart KOReader to use it."))
    return true
end

-- Events ----------------------------------------------------------------------

-- onNetworkConnected runs a moment after the event, so the rest of
-- KOReader handles Wi-Fi coming on first.
-- A check that ran within RECHECK_AFTER seconds, such as the one Check for
-- plugin update just ran after turning Wi-Fi on, isn't repeated.
local RECHECK_AFTER = 60

function Shisho:onNetworkConnected()
    if shared.reconnect then shared.reconnect.connected = true end
    -- Wi-Fi a sync while away turned on is known now, before that sync turns
    -- it off again.
    local background = self:inBackgroundSync()
    local waits = 0
    local function handle()
        -- This plugin's file browser or reader closed meanwhile, and the
        -- next one's state replaced this one's; or Wi-Fi went off again.
        if self.closed or not NetworkMgr:isConnected() then return end
        -- KOReader announces Wi-Fi once it has an address, and a connection
        -- the plugin made waits for the internet, then runs its own sync
        -- (settleOnceOnline). What this does follows that, rather than
        -- failing to reach anything first.
        if self:waitingForInternet() and waits < Wifi.ONLINE_POLLS then
            waits = waits + 1
            return UIManager:scheduleIn(1, handle)
        end
        if self:pairingAction() == "sign_in" then
            self:pairFromZip()
        end
        -- A clock set back since the check doesn't count as recent.
        local since = self.checked_at and os.time() - self.checked_at
        local actions = Sync.onConnected{
            servers = #self.state:enabledServers(),
            background = background or self:inBackgroundSync(),
            screen_saver = Device.screen_saver_mode and true or false,
            recent_check = since and since >= 0 and since < RECHECK_AFTER or false,
            checked_recently = Sync.checkedRecently(self:lastCheck(), os.time()),
            awaiting_restart = self.awaiting_restart and true or false,
        }
        if actions.check then
            self:checkForUpdate(false)
        end
        -- Whatever turned Wi-Fi on, what's waiting goes out, and an open
        -- book is checked for a newer place, pulled before the sync sends
        -- pages turned since (checkForNewerPlace).
        if actions.sync then
            if self:reading() then
                self:beginCheck()
                self:checkForNewerPlace(true, true)
            else
                self:syncAll(false)
            end
        elseif not next(self.attempts or {}) then
            -- No check of a wake's waits on this connection, so a snapshot
            -- it took mustn't stand for a later one.
            self:endCheck()
        end
    end
    UIManager:scheduleIn(1, handle)
end

-- onNetworkDisconnected lets go of Wi-Fi a wake held once it's off, as from
-- KOReader's menu, so a later connection isn't turned off at the window's
-- end.
function Shisho:onNetworkDisconnected()
    endWindow("disconnected")
end

-- onNetworkDisconnecting notes that Wi-Fi is going off through KOReader, as
-- when the person turns it off, so a reconnect under way isn't started again
-- (Wifi.takenAway).
function Shisho:onNetworkDisconnecting()
    if shared.reconnect then shared.reconnect.connected = nil end
    for attempt in pairs(self.attempts or {}) do attempt.announced = true end
end

-- waitingForInternet reports whether a connection the plugin made is up but
-- doesn't reach the internet yet (settleOnceOnline).
function Shisho:waitingForInternet()
    for attempt in pairs(self.attempts or {}) do
        if attempt.connected and not attempt.settled then return true end
    end
    return false
end

-- inBackgroundSync reports whether a sync while away turned Wi-Fi on a
-- moment ago. KOReader reports the connection up to a few seconds later.
function Shisho:inBackgroundSync()
    return shared.background_until ~= nil and os.time() <= shared.background_until
end

-- The reader -------------------------------------------------------------------

-- How long after the last page turn the place is written to the journal.
local RECORD_AFTER = 10

function Shisho:onReaderReady()
    -- Opening a book lands on a page, which isn't moving: only page turns
    -- from here on are.
    self.reader_ready = true
    self.last_page = self.ui.getCurrentPage and self.ui:getCurrentPage()
    self.last_page_turn = nil
    -- The status as the book opens, so a change while it's open is seen.
    self.open_status = self:openSummary()
    -- Opening a book never waits for Wi-Fi, nor for the lookup that says
    -- whether Wi-Fi reaches the internet: both come after it's drawn.
    self:beginCheck()
    UIManager:nextTick(function() self:onOpen() end)
end

-- onOpen checks the book just opened for a newer place (Sync.onOpen).
function Shisho:onOpen()
    if self.closed or not self.reader_ready then return end
    local servers = self.state:enabledServers()
    local action = Sync.onOpen{
        mode = self:wifiSyncMode(),
        servers = #servers,
        syncable = #Sync.syncable(servers),
        online = #servers > 0 and NetworkMgr:isConnected() and NetworkMgr:isOnline() or false,
        wifi_turns_on = self:wifiTurnsOnByItself("away"),
        wifi_failed_recently = self:wifiFailedRecently(),
    }
    if action == "pull" then
        self:pullOpenBook(false)
        self:endCheck()
    elseif action == "sync" then
        self:checkForNewerPlace(true)
    elseif action == "wifi" then
        self:checkWhileAway(true)
    else
        self:endCheck()
    end
end

function Shisho:onPageUpdate(page)
    if not self.reader_ready or page == nil or page == self.last_page then return end
    self.page_turns = (self.page_turns or 0) + 1
    self:observeStatus()
    self.last_page = page
    self.last_page_turn = os.time()
    self.pages_since_sync = (self.pages_since_sync or 0) + 1
    -- Whether Wi-Fi is connected is cheap to ask; whether it reaches the
    -- internet is a lookup, which waits only once there's a connection.
    local action = Sync.afterPage(self.pages_since_sync, Sync.dueAfterPages(self.pages_since_sync) and NetworkMgr:isConnected())
    if action == "reset" then
        self.pages_since_sync = 0
    elseif action == "sync" then
        -- After the page is drawn, so the turn itself isn't held up.
        UIManager:nextTick(function() self:syncWhileOnline() end)
    end
    if not self.record_task then
        self.record_task = function() self:recordPosition(true) end
    end
    UIManager:unschedule(self.record_task)
    UIManager:scheduleIn(RECORD_AFTER, self.record_task)
end

function Shisho:onCloseDocument()
    if self.record_task then UIManager:unschedule(self.record_task) end
    self:observeStatus()
    self:recordPosition(true)
    self.reader_ready = nil
    self:syncWhileOnline()
end

--[[--
syncWhileOnline syncs on Wi-Fi that's already on, as a book closes, the
device sleeps, or every few pages, so a device that stays online keeps
Shisho current. It never turns Wi-Fi on, doesn't repeat a sync that just ran,
and pulls no position: a question mid-read, or as a book closes, would only
get in the way.
]]
function Shisho:syncWhileOnline()
    if #self.state:enabledServers() == 0 then return end
    if Sync.ranRecently(self.synced_at, os.time()) then return end
    if not (NetworkMgr:isConnected() and NetworkMgr:isOnline()) then return end
    -- A server that just failed is left out for a while, so one that's down
    -- doesn't hold up reading every few pages.
    self:syncAll(false, true, true)
end

function Shisho:onSuspend()
    -- KOReader has turned Wi-Fi off for sleep, ending any connection the
    -- plugin was waiting for. A background reconnect still coming up is
    -- stopped, so it isn't waited for behind the sleep screen, and doesn't
    -- turn Wi-Fi off under the sleep sync.
    local reconnecting = shared.window ~= nil
    for attempt in pairs(self.attempts or {}) do
        if attempt.reconnecting or attempt.held_wait then reconnecting = true end
    end
    self:cancelAttempt()
    self:endCheck()
    -- A wake that waited for the sleep screen to close is over, even if
    -- KOReader announces it closing on the way to sleep.
    self.wake_waiting = nil
    if self.wake_task then UIManager:unschedule(self.wake_task) end
    if reconnecting and NetworkMgr.pending_connectivity_check and managerHas("unscheduleConnectivityCheck") then
        NetworkMgr:unscheduleConnectivityCheck()
    end
    local stopped = stopLeftoverReconnects(true)
    -- The reconnect may just have turned the radio on, after KOReader looked
    -- whether to turn it off, and would now leave it on. KOReader looks again
    -- before the device sleeps.
    if stopped and reconnecting and reconnectIsScript() and NetworkMgr:isWifiOn() and not NetworkMgr:isConnected()
        and managerHas("disableWifi") then
        NetworkMgr:disableWifi()
    end
    if self.record_task then UIManager:unschedule(self.record_task) end
    self:observeStatus()
    self:recordPosition(true)
    self:armDailyWakeup()
    local servers = self.state:enabledServers()
    local now = os.time()
    local online = #servers > 0 and NetworkMgr:isConnected() and NetworkMgr:isOnline() or false
    -- Held Wi-Fi that's up syncs before it goes off; otherwise it goes off
    -- first, and the sleep sync turns Wi-Fi on behind the sleep screen.
    if not online then endWindow("sleep") end
    -- With Wi-Fi left on, as on Android, going to sleep syncs at no cost. (A
    -- Kobo's Wi-Fi is already off by now: KOReader turns it off first.)
    -- Otherwise, the setting turns Wi-Fi on, at most once an hour or every
    -- time. KOReader puts the device to sleep only once this returns, so
    -- behind the sleep screen the sync is done by then.
    local action = Sync.onSleep{
        online = online,
        syncable = #Sync.syncable(servers),
        mode = self:wifiSyncMode(),
        last_synced = Sync.lastSynced(servers),
        last_attempt = self.state:get("sleep_sync_attempted"),
        wifi_turns_on = self:wifiTurnsOnByItself(),
        wifi_failed_recently = self:wifiFailedRecently(),
        now = now,
    }
    if action == "sync" then
        self:syncWhileOnline()
    elseif action == "full" then
        self:syncAll(false, true)
    elseif action == "wifi" then
        -- Counted when tried, so a server that's down doesn't turn Wi-Fi on
        -- at every sleep. It pulls no position: a question would wait on a
        -- sleeping screen. Wi-Fi it turned on goes off again before the
        -- device sleeps: a Kobo can fail to sleep, or hang, with Wi-Fi on.
        self.state:set("sleep_sync_attempted", now)
        self.state:flush()
        self:syncWhileAway(true)
    end
    endWindow("sleep")
end

--[[--
syncWhileAway syncs while the person is away, as the device goes to sleep or
at the daily time: on Wi-Fi already on, or on Wi-Fi it turns on and off
again (goOnline). Behind the sleep screen, it returns once the sync is done.
It pulls no position going to sleep, since a question would wait on a
sleeping screen.
]]
function Shisho:syncWhileAway(going_to_sleep)
    local context = Device.screen_saver_mode and "asleep" or "away"
    self:goOnline(context, function() self:syncAll(false, going_to_sleep) end)
end

-- syncNow is the menu's Sync now, and KOReader's gesture action for it.
function Shisho:syncNow()
    if #self.state:servers() == 0 then
        self:syncAll(true)
        return
    end
    if self:noneEnabled() then return end
    self:goOnline("tapped", function() self:syncAll(true) end, "sync_now")
end

-- Getting online ---------------------------------------------------------------
-- How the plugin gets online is decided in shisho/wifi (ADR 0029), and only
-- these functions use KOReader's network manager to do it. The parts of it
-- that aren't KOReader's documented calls are checked before use.

-- CLOSE_AT_MOST is how many messages a connection behind the sleep screen
-- can leave there that the plugin closes.
local CLOSE_AT_MOST = 10

-- wifiFacts is what shisho/wifi decides from, for context. Whether Wi-Fi
-- reaches the internet is a lookup, made only with check_online.
function Shisho:wifiFacts(context, check_online)
    local restore = deviceHas("hasWifiRestore")
    -- Held Wi-Fi may be off for now: its reconnect is yet to turn it on, is
    -- about to start again (startReconnect), or gave up a moment ago.
    local held = shared.window and (NetworkMgr:isWifiOn() or NetworkMgr.pending_connectivity_check
        or shared.reconnect and shared.reconnect.starting)
    return {
        context = context,
        online = check_online and NetworkMgr:isConnected() and NetworkMgr:isOnline() and true or false,
        restore = restore,
        reconnect = restore and managerHas("restoreWifiAsync", "scheduleConnectivityCheck",
            "unscheduleConnectivityCheck"),
        seamless = deviceHas("hasSeamlessWifiToggle"),
        turn_on = G_reader_settings:readSetting("wifi_enable_action") == "turn_on",
        koreader_reconnecting = NetworkMgr.pending_connectivity_check == true,
        held = held and true or false,
        was_on = NetworkMgr.wifi_was_on and true or false,
        auto_restore = G_reader_settings:isTrue("auto_restore_wifi"),
        reconnect_known = self.state:get("reconnect_connected") == true,
        can_block = managerHas("goOnlineToRun"),
        scan_freezes = not deviceHas("isKindle"),
        can_turn_on = managerHas("turnOnWifiAndWaitForConnection"),
    }
end

-- noteReconnect notes whether the background reconnect reaches the network
-- the device was last on (Wifi.fallback's reconnect_known).
function Shisho:noteReconnect(known)
    if (self.state:get("reconnect_connected") == true) == known then return end
    self.state:set("reconnect_connected", known or nil)
    self.state:flush()
end

-- wifiFailedRecently reports whether Wi-Fi a sync while away turned on
-- failed to connect a short while ago (Sync.wifiFailedRecently).
function Shisho:wifiFailedRecently()
    return Sync.wifiFailedRecently(self.state:get("wifi_failed_at"), os.time())
end

-- awayContext is the context a sync while away has now: behind the sleep
-- screen, or with the device awake.
local function awayContext()
    return Device.screen_saver_mode and "asleep" or "away"
end

-- wifiTurnsOnByItself reports whether a sync while the person is away, in
-- context (the current one by default), can turn Wi-Fi on. It never leaves
-- a question on the screen.
function Shisho:wifiTurnsOnByItself(context)
    return Wifi.turnsOnByItself(self:wifiFacts(context or awayContext()))
end

local WIFI_NOTES = {
    asks = _("On this device, KOReader asks before turning Wi-Fi on, so this sync only happens when Wi-Fi is already on. To let it turn Wi-Fi on by itself, set Settings > Network > Action when Wi-Fi is off to Turn on."),
    cannot = _("This device can't turn Wi-Fi on without you, so this sync only happens when Wi-Fi is already on."),
}

-- wifiNote is what to tell someone about a sync that happens while they're
-- away, mostly behind the sleep screen, when it can't turn Wi-Fi on by
-- itself, or nil when it can.
function Shisho:wifiNote()
    local note = Wifi.note(self:wifiFacts("asleep"))
    return note and WIFI_NOTES[note]
end

-- withWifiNote is text followed by wifiNote, when there is one.
function Shisho:withWifiNote(text)
    local note = self:wifiNote()
    return note and text .. "\n\n" .. note or text
end

-- markBackground notes that a sync while away is using Wi-Fi it turned on,
-- so KOReader's announcement of the connection, which can come a few seconds
-- later, after the sync and its cleanup, doesn't sync again.
function Shisho:markBackground()
    shared.background_until = os.time() + RECHECK_AFTER
end

--[[--
openWindow holds Wi-Fi attempt is turning on, at a wake in the file browser,
for Sync.WAKE_WINDOW from now, so a book opened meanwhile, by the reader's own
plugin, checks for a newer place over it rather than connecting again. It
goes off when the window ends or the device sleeps, whichever comes first,
with KOReader's note of whether Wi-Fi was on as it was before.
]]
function Shisho:openWindow(attempt, action)
    endWindow("replaced")
    local window = { was_on = attempt.was_on, via_reconnect = action == "reconnect" }
    window.task = function() if shared.window == window then endWindow("timer") end end
    shared.window = window
    attempt.window = window
    UIManager:scheduleIn(Sync.WAKE_WINDOW, window.task)
end

--[[--
goOnline runs callback once online, getting online as shisho/wifi decides
for context: "away" for a sync while the person is away and the device is
awake, "asleep" for one behind the sleep screen, which returns only once
callback has run or connecting failed, and "tapped" for something the person
tapped. From opts, on_failed runs when connecting fails, but not when the
device sleeps or the plugin closes first; with hold, Wi-Fi a sync while
away turns on stays on for Sync.WAKE_WINDOW (Wifi.holds, openWindow); and
check marks a check for a newer place, which gives up rather than fall back
to a turn-on that freezes the screen (Wifi.fallback).

A request while the plugin is already getting online joins that attempt,
so two taps don't connect twice or ask twice, and one with the key of a
request already waiting, such as a second Sync now, runs once. Once
everything waiting has run, Wi-Fi a sync while away turned on goes off
again (Wifi.afterConnected), and KOReader's note of whether Wi-Fi was on is
put back as it was, as after a connection that failed, so Restore Wi-Fi
connection on resume keeps doing what it did. Wi-Fi left on for something
tapped stays noted as on, as KOReader's own turn-on notes it.
]]
function Shisho:goOnline(context, callback, key, opts)
    opts = opts or {}
    local current = self.attempt
    if current and not current.settled then
        if not (key and current.keys[key]) then
            table.insert(current.callbacks, callback)
            if key then current.keys[key] = true end
            if opts.on_failed then table.insert(current.failed, opts.on_failed) end
        end
        if context == "tapped" then
            current.tapped = true
            self:showConnecting(current)
        end
        return
    end
    local facts = self:wifiFacts(context, true)
    facts.check = opts.check and true or false
    local action, assume_turn_on = Wifi.plan(facts)
    if action == "run" then
        callback()
        return
    end
    if not action then
        logger.dbg("Shisho: not turning Wi-Fi on for a sync while away")
        return
    end
    local attempt = {
        context = context,
        facts = facts,
        callbacks = { callback },
        failed = { opts.on_failed },
        keys = key and { [key] = true } or {},
        tapped = context == "tapped",
        was_on = self:wifiWasOn(),
        radio_was_on = NetworkMgr:isWifiOn(),
        hold = opts.hold,
        reconnect = {},
        timers = {},
    }
    if context ~= "tapped" then self:markBackground() end
    if Wifi.holds{ hold = opts.hold, context = context, action = action, radio_was_on = attempt.radio_was_on } then
        self:openWindow(attempt, action)
    end
    self.attempts = self.attempts or {}
    self.attempts[attempt] = true
    -- A thrown error from KOReader's network manager, as one that changed
    -- under the plugin might throw, gives up rather than breaking the sync.
    local ok, err = pcall(self.startAttempt, self, attempt, action, assume_turn_on)
    if not ok then
        logger.warn("Shisho: getting online failed:", err)
        self:settleAttempt(attempt, false)
    end
end

-- schedule runs fn in seconds as part of attempt, and not once the attempt
-- is settled or cancelled. It returns the task, to unschedule it sooner.
function Shisho:schedule(attempt, seconds, fn)
    local task = function()
        if not attempt.settled then fn() end
    end
    table.insert(attempt.timers, task)
    UIManager:scheduleIn(seconds, task)
    return task
end

-- showConnecting shows the plugin's short message while something tapped
-- waits for Wi-Fi.
function Shisho:showConnecting(attempt)
    if not attempt.tapped or attempt.message then return end
    attempt.message = InfoMessage:new{ text = _("Turning Wi-Fi on…") }
    UIManager:show(attempt.message)
    UIManager:forceRePaint()
end

function Shisho:closeConnecting(attempt)
    if attempt.message then
        UIManager:close(attempt.message)
        attempt.message = nil
    end
end

--[[--
settleAttempt ends attempt: once connected, it runs what's waiting, then
turns off Wi-Fi the plugin turned on (owned) when it should, putting back
KOReader's note of whether Wi-Fi was on. Failed, it puts the note back. It
runs once. Unless cancelled, as when the device sleeps or the plugin
closes, a failed attempt runs what waits to hear of it, and ends a window
it opened: nothing came up to hold.
]]
function Shisho:settleAttempt(attempt, connected, owned, dropped, cancelled)
    if attempt.settled then return end
    attempt.settled = true
    if self.attempt == attempt then self.attempt = nil end
    if self.attempts then self.attempts[attempt] = nil end
    for __, task in ipairs(attempt.timers) do UIManager:unschedule(task) end
    self:closeConnecting(attempt)
    if not connected then
        -- Wi-Fi that went off meanwhile leaves the note to what turned it
        -- off, as the person in KOReader's menu. Something tapped whose
        -- Wi-Fi is still up, as when a closing reader drops it, keeps the
        -- note KOReader set for it. Otherwise it goes back as it was, so a
        -- sync while away never changes what KOReader restores at wake.
        -- KOReader's own reconnect, which the plugin only waited for, keeps
        -- the note KOReader left, as cleared after one that failed.
        if not dropped and not attempt.waiting and not (attempt.tapped and NetworkMgr:isConnected()) then
            restoreWifiWasOn(attempt.was_on)
        end
        -- No connection of the plugin's is to come, so the next one that
        -- does, as when the person turns Wi-Fi on, syncs as usual.
        if attempt.context ~= "tapped" then shared.background_until = nil end
        if not cancelled then
            if attempt.window and shared.window == attempt.window then endWindow("failed") end
            -- Wi-Fi a sync while away turned on that didn't connect, as out
            -- of range, isn't turned on again at every sleep and wake.
            -- Wi-Fi something else took away says nothing about that.
            if attempt.context ~= "tapped" and (not attempt.waiting or attempt.held_wait)
                and not dropped and not attempt.reconnect.taken then
                self.state:set("wifi_failed_at", os.time())
                self.state:flush()
            end
            for __, on_failed in ipairs(attempt.failed) do
                local ok, err = pcall(on_failed)
                if not ok then logger.warn("Shisho: reporting a failed connection failed:", err) end
            end
        end
        return
    end
    local away = attempt.context ~= "tapped"
    -- Wi-Fi the plugin got online on works again, however it got there.
    if owned and self.state:get("wifi_failed_at") then
        self.state:set("wifi_failed_at", nil)
        self.state:flush()
    end
    -- Whether the background reconnect reaches the network here, so a
    -- check that later can't reconnect takes it as out of range, or as a
    -- network saved only in KOReader, which only the direct turn-on reaches
    -- (Wifi.fallback). Held Wi-Fi a reader waited for came from the file
    -- browser's attempt, which closed before it connected.
    local window = attempt.held_wait and shared.window or attempt.window
    if owned and attempt.reconnecting and not attempt.fell_back then
        self:noteReconnect(true)
    elseif owned and attempt.fell_back and not attempt.reconnect.taken then
        self:noteReconnect(false)
    elseif attempt.held_wait and window and window.via_reconnect and not window.fell_back then
        self:noteReconnect(true)
    end
    -- Requests that join while these run start an attempt of their own.
    for __, callback in ipairs(attempt.callbacks) do
        local ok, err = pcall(callback)
        if not ok then logger.warn("Shisho: running once online failed:", err) end
    end
    -- A Kobo can't sleep with Wi-Fi on, and someone who keeps Wi-Fi off
    -- doesn't want it left on.
    local held = attempt.window ~= nil and shared.window == attempt.window
    local after = Wifi.afterConnected{
        owned = owned, away = away, radio_was_on = attempt.radio_was_on, tapped = attempt.tapped, held = held,
    }
    if after == "turn_off" then
        turnWifiOff(attempt.was_on)
    elseif after == "restore_note" then
        restoreWifiWasOn(attempt.was_on)
    elseif after == "release" then
        -- Something tapped joined: Wi-Fi stays on, as for anything tapped,
        -- and the window doesn't turn it off later.
        UIManager:unschedule(attempt.window.task)
        shared.window = nil
    end
    if held and after ~= "release" then noteWindowUse() end
    if away then self:markBackground() end
end

-- cancelAttempt drops every attempt under way, including one handed to
-- KOReader, as the device goes to sleep, when KOReader turns Wi-Fi off and
-- cancels its connectivity check itself, or as this plugin's file browser or
-- reader closes, whose state the next one's replaces. Their timers and
-- callbacks would otherwise run later, as after the device wakes, under a
-- reconnect that isn't the plugin's. A window one opened stays, so the reader
-- that opens next waits for that Wi-Fi rather than connecting again, and it
-- still goes off at the window's end or at sleep.
function Shisho:cancelAttempt()
    for attempt in pairs(self.attempts or {}) do self:settleAttempt(attempt, false, nil, nil, true) end
end

-- contextOf is the context attempt now has: something tapped joined to a
-- sync while away makes it tapped, unless the sleep screen came up since.
local function contextOf(attempt)
    if attempt.tapped and not Device.screen_saver_mode then return "tapped" end
    return attempt.context
end

function Shisho:startAttempt(attempt, action, assume_turn_on)
    if action == "block" then
        return self:goOnlineBlocking(attempt, assume_turn_on)
    end
    if action == "block_reconnect" then
        return self:reconnectBlocking(attempt)
    end
    if action == "usual" then
        return self:goOnlineUsually(attempt)
    end
    -- The rest wait in the background, and later requests join them.
    self.attempt = attempt
    self:showConnecting(attempt)
    if action == "wait" then
        -- KOReader's own reconnect makes its own connection, which stays on.
        attempt.waiting = true
        -- Held Wi-Fi still coming up is the plugin's own reconnect, from a
        -- file browser that closed meanwhile, so its failure counts.
        attempt.held_wait = attempt.facts.held
        if attempt.facts.reconnect then
            -- One whose beginning the plugin didn't see has no began.
            shared.reconnect = shared.reconnect or { looks = 0 }
            attempt.reconnect = shared.reconnect
            attempt.start = function()
                NetworkMgr:restoreWifiAsync()
                -- The check KOReader began for its reconnect goes on.
                if not NetworkMgr.pending_connectivity_check then NetworkMgr:scheduleConnectivityCheck() end
            end
            -- The file browser closed before it could start it.
            if attempt.reconnect.starting then self:startReconnect(attempt, Wifi.START_AGAIN_AFTER) end
            self:watchReconnect(attempt)
        end
        self:waitForConnection(attempt, false, function()
            if Wifi.afterWaitFailed(contextOf(attempt)) == "usual" then
                self:goOnlineUsually(attempt)
            else
                self:settleAttempt(attempt, false)
            end
        end)
    elseif action == "reconnect" then
        self:reconnect(attempt)
    end
end

--[[--
reconnect turns Wi-Fi on in the background, as KOReader's Restore Wi-Fi
connection on resume does, so the screen keeps responding: KOReader's
reconnect, then its connectivity check, which settles attempt once Wi-Fi is
up. The reconnect reports no failure, and on a Kobo knows only the networks
the Kobo itself saved, so the plugin gives up after its own timeout and
falls back (fallBack). Before that it cancels its own attempt, including
the check, so KOReader's own timeout can't turn Wi-Fi off under what
follows, but never turns off Wi-Fi that was on before, or that something
else is turning on.
]]
function Shisho:reconnect(attempt)
    attempt.reconnecting = true
    shared.reconnect = newReconnect()
    attempt.reconnect = shared.reconnect
    attempt.start = function()
        if not NetworkMgr:isWifiOn() then self:ownRadio(attempt) end
        attempt.timeout = self:schedule(attempt, Wifi.RECONNECT_TIMEOUT, function() self:reconnectTimedOut(attempt) end)
        if NetworkMgr.pending_connectivity_check then NetworkMgr:unscheduleConnectivityCheck() end
        NetworkMgr:restoreWifiAsync()
        NetworkMgr:scheduleConnectivityCheck(function() self:settleOnceOnline(attempt) end)
    end
    stopLeftoverReconnects()
    if radioSwitching() then
        self:startReconnect(attempt, Wifi.SWITCHING_EVERY)
    else
        attempt.start()
    end
    self:watchReconnect(attempt)
end

-- reconnectTimedOut gives up on attempt's background reconnect (reconnect).
function Shisho:reconnectTimedOut(attempt)
    -- The plugin's reconnect got an address, and attempt waits for it to
    -- reach the internet (settleOnceOnline).
    if attempt.connected then return end
    -- Wi-Fi the plugin's reconnect brought up would have been seen by now, so
    -- this connection is someone else's, as from KOReader's Wi-Fi menu, which
    -- replaced the plugin's check.
    if NetworkMgr:isConnected() and NetworkMgr:isOnline() then
        return self:settleAttempt(attempt, true, false)
    end
    if NetworkMgr.pending_connection then
        -- Someone is turning Wi-Fi on another way, as in KOReader's Wi-Fi
        -- menu, which replaced the plugin's check with its own.
        return self:waitForConnection(attempt, false, function() self:fallBack(attempt) end)
    end
    logger.info("Shisho: KOReader's background reconnect didn't connect; falling back")
    NetworkMgr:unscheduleConnectivityCheck()
    stopLeftoverReconnects()
    if not attempt.radio_was_on and managerHas("disableWifi") then NetworkMgr:disableWifi() end
    self:fallBack(attempt)
end

-- wifiTaken reports whether something else turned Wi-Fi off under attempt's
-- background reconnect (Wifi.takenAway).
local function wifiTaken(attempt)
    local reconnect = attempt.reconnect
    local on = NetworkMgr:isWifiOn() and true or false
    local doing = reconnectIsScript() and not on and scriptWithoutWifi()
    attempt.stranded = doing == "waiting" and (attempt.stranded or 0) + 1 or 0
    return Wifi.takenAway{
        script = reconnectIsScript(),
        on = on,
        stranded = attempt.stranded,
        -- Something holding up KOReader's event loop makes looks late.
        done_after = doing == "done" and reconnect.began
            and math.max(reconnect.looks, os.time() - reconnect.began) or nil,
        connected = attempt.connected or reconnect.connected,
        announced = attempt.announced,
        again = reconnect.taken,
    }
end

--[[--
watchReconnect looks every second whether something else turned Wi-Fi off
under attempt's background reconnect, and starts it again if so (startAgain).
attempt.reconnect is that reconnect: when it began, and how many looks since;
connected once KOReader announced its connection; taken once Wi-Fi was taken
from it; and starting while it waits to start (startReconnect). It's shared,
so a book opened meanwhile, whose reader waits for the same reconnect, goes on
from there rather than start it once more.
]]
function Shisho:watchReconnect(attempt)
    if not reconnectIsScript() then return end
    local function look()
        -- From here on, settleOnceOnline looks, or KOReader connects its own
        -- way (goOnlineUsually, fallBack).
        if attempt.connected or attempt.reconnect_over then return end
        attempt.reconnect.looks = attempt.reconnect.looks + 1
        if not attempt.reconnect.starting and wifiTaken(attempt) then self:startAgain(attempt) end
        self:schedule(attempt, 1, look)
    end
    self:schedule(attempt, 1, look)
end

-- ownRadio notes that the radio is off now, so what attempt's reconnect turns
-- on is the plugin's, even where something else, as a Bluetooth plugin, had it
-- on when attempt began. That includes holding it for a book (openWindow).
function Shisho:ownRadio(attempt)
    if not attempt.radio_was_on then return end
    attempt.radio_was_on = false
    if Wifi.holds{ hold = attempt.hold, context = attempt.context, action = "reconnect", radio_was_on = false } then
        self:openWindow(attempt, "reconnect")
    end
end

-- startAgain starts attempt's background reconnect again, after something
-- else turned Wi-Fi off under it. What's left of the first one goes first,
-- and KOReader's check for it, which would take a connection the person makes
-- meanwhile for the plugin's.
function Shisho:startAgain(attempt)
    logger.info("Shisho: something turned Wi-Fi off while it was connecting; reconnecting")
    attempt.reconnect.taken = true
    attempt.connected, attempt.reconnect.connected = nil, nil
    if attempt.reconnecting then self:ownRadio(attempt) end
    if attempt.timeout then UIManager:unschedule(attempt.timeout) end
    if attempt.reconnecting and NetworkMgr.pending_connectivity_check then NetworkMgr:unscheduleConnectivityCheck() end
    stopLeftoverReconnects()
    self:startReconnect(attempt, Wifi.START_AGAIN_AFTER)
end

-- startReconnect starts attempt's background reconnect in seconds, or later
-- while a script is still turning the radio on or off, giving up on one that
-- takes too long, which isn't being out of range. What the person does with
-- Wi-Fi meanwhile stands: turned off, attempt gives up, and turned on, it waits
-- for that connection, which isn't the plugin's to turn off or hold.
function Shisho:startReconnect(attempt, seconds, tries)
    tries = tries or 0
    attempt.reconnect.starting = true
    self:schedule(attempt, seconds, function()
        local switching = radioSwitching()
        if switching and tries < Wifi.SWITCHING_POLLS then
            return self:startReconnect(attempt, Wifi.SWITCHING_EVERY, tries + 1)
        end
        attempt.reconnect.starting = nil
        local theirs = NetworkMgr.pending_connection or NetworkMgr:isConnected()
        if theirs and shared.window then
            UIManager:unschedule(shared.window.task)
            shared.window = nil
        end
        if not theirs and not attempt.announced then
            if not switching then return attempt.start() end
            logger.info("Shisho: Wi-Fi is still being turned on or off; not reconnecting")
            attempt.reconnect.taken = true
            if contextOf(attempt) == "tapped" then return self:fallBack(attempt) end
            return self:settleAttempt(attempt, false)
        end
        -- An attempt that waits for a connection sees either by itself.
        if attempt.waiting then return end
        if theirs then
            return self:waitForConnection(attempt, false, function() self:fallBack(attempt) end)
        end
        self:settleAttempt(attempt, false, nil, true)
    end)
end

-- readyToBlock stops what's left of an earlier reconnect before attempt
-- connects behind the sleep screen. When the radio is still being turned on or
-- off after that, connecting now could freeze the device, so it gives attempt
-- up, which isn't being out of range, and returns false.
function Shisho:readyToBlock(attempt)
    if stopLeftoverReconnects(true) then return true end
    logger.info("Shisho: Wi-Fi is still being turned on or off; not connecting behind the sleep screen")
    attempt.reconnect.taken = true
    self:settleAttempt(attempt, false)
    return false
end

--[[--
reconnectBlocking makes the background reconnect behind the sleep screen,
where nothing else runs and the device must not sleep before the sync is
done, so it looks for the connection itself rather than leave that to
KOReader's connectivity check. The reconnect turns Wi-Fi off when it finds no
network, which ends the wait early. Nothing is shown, and the power button is
heard once it's over, RECONNECT_TIMEOUT at most plus what settleOnceOnline
allows for reaching the internet. Wi-Fi something else took away isn't
reconnected, which would keep the button dead for longer, but it isn't out of
range either (settleAttempt).
]]
function Shisho:reconnectBlocking(attempt)
    attempt.reconnecting = true
    if not self:readyToBlock(attempt) then return end
    attempt.reconnect = newReconnect()
    NetworkMgr:restoreWifiAsync()
    local connected, seen_on = false, false
    for look = 1, Wifi.BLOCK_POLLS do
        ffiUtil.usleep(Wifi.BLOCK_EVERY * 1000 * 1000)
        if NetworkMgr:isConnected() then
            connected = true
            break
        end
        if NetworkMgr:isWifiOn() then
            seen_on = true
        elseif seen_on then
            attempt.reconnect.looks = look * Wifi.BLOCK_EVERY
            attempt.reconnect.taken = wifiTaken(attempt)
            if attempt.reconnect.taken or attempt.stranded == 0 then break end
        end
    end
    local deadline = os.time() + Wifi.ONLINE_WAIT
    for __ = 1, connected and Wifi.ONLINE_POLLS or 0 do
        local asked = os.time()
        if NetworkMgr:isOnline() or os.time() - asked >= Wifi.SLOW_LOOKUP or os.time() >= deadline then break end
        ffiUtil.usleep(Wifi.ONLINE_EVERY * 1000 * 1000)
    end
    if connected and NetworkMgr:isConnected() then return self:settleAttempt(attempt, true, true) end
    -- Wi-Fi that connected and then went off wasn't out of range.
    if connected then attempt.reconnect.taken = true end
    logger.info("Shisho: KOReader's background reconnect didn't connect behind the sleep screen")
    stopLeftoverReconnects(true)
    if not attempt.radio_was_on and managerHas("disableWifi") then NetworkMgr:disableWifi() end
    self:settleAttempt(attempt, false)
end

--[[--
settleOnceOnline settles attempt, a connection the plugin made, once Wi-Fi
reaches the internet. KOReader runs its callbacks once Wi-Fi has an address
on the network, and a Kobo's background reconnect has one a moment before it
can reach anything, so a sync started then couldn't reach the server. After
a while (Wifi.ONLINE_WAIT), or one lookup that waits on the network, it
settles anyway, and what's waiting reports what it couldn't reach. Wi-Fi
dropping meanwhile gives attempt up, unless something else turned it off
under the plugin's reconnect (startAgain). Requests meanwhile join it.
]]
function Shisho:settleOnceOnline(attempt)
    if attempt.settled or attempt.connected then return end
    attempt.connected = true
    if not self.attempt then self.attempt = attempt end
    local deadline = os.time() + Wifi.ONLINE_WAIT
    local polls = 0
    local function dropped()
        if attempt.reconnecting and not attempt.fell_back then
            if wifiTaken(attempt) then return self:startAgain(attempt) end
            -- Taken once more. KOReader noted Wi-Fi as on when it connected,
            -- which settling puts back, as whatever took it won't.
            if not attempt.announced and not NetworkMgr:isWifiOn() then
                attempt.reconnect.taken = true
                return self:settleAttempt(attempt, false)
            end
        end
        self:settleAttempt(attempt, false, nil, true)
    end
    local function look()
        polls = polls + 1
        if not NetworkMgr:isConnected() then return dropped() end
        if os.time() >= deadline or polls > Wifi.ONLINE_POLLS then
            return self:settleAttempt(attempt, true, true)
        end
        local started = os.time()
        local online = NetworkMgr:isOnline()
        if not NetworkMgr:isConnected() then return dropped() end
        if online or os.time() - started >= Wifi.SLOW_LOOKUP then
            return self:settleAttempt(attempt, true, true)
        end
        self:schedule(attempt, Wifi.ONLINE_EVERY, look)
    end
    look()
end

-- fallBack follows a background reconnect that gave up (Wifi.fallback).
function Shisho:fallBack(attempt)
    attempt.fell_back = true
    attempt.reconnect_over = true
    if attempt.window then attempt.window.fell_back = true end
    self:closeConnecting(attempt)
    restoreWifiWasOn(attempt.was_on)
    local context = contextOf(attempt)
    local facts = {}
    for k, v in pairs(attempt.facts) do facts[k] = v end
    facts.context = context
    local next_action = Wifi.fallback(facts)
    -- A sync while away doesn't turn Wi-Fi on behind a sleep screen that
    -- came up meanwhile, nor where Wi-Fi was on but connected to nothing:
    -- KOReader turns Wi-Fi off when its own attempt fails.
    if context ~= "tapped" and (Device.screen_saver_mode or attempt.radio_was_on) then next_action = nil end
    if next_action == "usual" then
        self:goOnlineUsually(attempt)
    elseif next_action == "turn_on" then
        -- Called directly, so Turn on isn't consulted. It shows KOReader's
        -- Connecting message.
        self:watchForFailure(attempt, true)
        local turned_on = NetworkMgr:turnOnWifiAndWaitForConnection(function()
            self:settleOnceOnline(attempt)
        end)
        if turned_on == false then self:settleAttempt(attempt, false) end
    else
        self:settleAttempt(attempt, false)
    end
end

-- goOnlineUsually goes KOReader's documented way, which follows Turn on and,
-- for something tapped, may ask, as it always did. KOReader then has the
-- connection in hand, so later requests start their own.
function Shisho:goOnlineUsually(attempt)
    attempt.waiting = false
    attempt.reconnect_over = true
    if self.attempt == attempt then self.attempt = nil end
    self:closeConnecting(attempt)
    -- KOReader may scan for networks, which one left would turn Wi-Fi off under.
    stopLeftoverReconnects(true)
    local tapped = contextOf(attempt) == "tapped"
    -- A question may be waiting on the person, who may answer it late.
    self:watchForFailure(attempt, not tapped)
    local function connected() self:settleOnceOnline(attempt) end
    if tapped then
        NetworkMgr:runWhenOnline(connected)
    else
        NetworkMgr:willRerunWhenOnline(connected)
    end
end

-- watchForFailure looks for a connection KOReader is making the usual way
-- having failed, which KOReader reports to no one and marks by clearing its
-- note of whether Wi-Fi was on. It puts the note back as attempt found it,
-- and with settle, gives attempt up then, so what joined it doesn't wait for
-- ever. It looks until attempt settles, for a while, since KOReader may ask
-- first and the person may take a while to answer, and gives up after.
function Shisho:watchForFailure(attempt, settle)
    local polls = 0
    local function look()
        -- Connected, it waits for the internet (settleOnceOnline) instead.
        if attempt.connected then return end
        polls = polls + 1
        if not (NetworkMgr.pending_connection or NetworkMgr.pending_connectivity_check or NetworkMgr:isConnected()) then
            restoreWifiWasOn(attempt.was_on)
            if settle then return self:settleAttempt(attempt, false) end
        end
        if polls >= Wifi.WATCH_POLLS then return self:settleAttempt(attempt, false) end
        self:schedule(attempt, Wifi.WATCH_EVERY, look)
    end
    self:schedule(attempt, Wifi.WATCH_EVERY, look)
end

-- waitForConnection waits for a connection something else is making, such
-- as KOReader's own reconnect at wake, rather than starting another, and
-- settles attempt once it's up, or runs on_failed once it gives up.
function Shisho:waitForConnection(attempt, owned, on_failed)
    local polls = 0
    local function poll()
        polls = polls + 1
        if NetworkMgr:isConnected() then
            if NetworkMgr:isOnline() then return self:settleAttempt(attempt, true, owned) end
        elseif not (NetworkMgr.pending_connectivity_check or NetworkMgr.pending_connection
            or attempt.reconnect.starting) then
            return on_failed()
        end
        if polls >= Wifi.WAIT_POLLS then return on_failed() end
        self:schedule(attempt, 1, poll)
    end
    self:schedule(attempt, 1, poll)
end

--[[--
goOnlineBlocking waits for Wi-Fi behind the sleep screen with KOReader's own
blocking wait, which only runs when KOReader's Turn on is set, so with
assume_turn_on, Turn on is set in memory for the length of the wait alone,
and put back even on error. It closes every message the connection left on
the sleep screen, where they would stay until someone woke the device, and
then syncs.
]]
function Shisho:goOnlineBlocking(attempt, assume_turn_on)
    if not self:readyToBlock(attempt) then return end
    local top = UIManager:getTopmostVisibleWidget()
    local saved = G_reader_settings:readSetting("wifi_enable_action")
    if assume_turn_on then G_reader_settings:saveSetting("wifi_enable_action", "turn_on") end
    local ok, connected = pcall(NetworkMgr.goOnlineToRun, NetworkMgr, function() end)
    if assume_turn_on then
        if saved == nil then
            G_reader_settings:delSetting("wifi_enable_action")
        else
            G_reader_settings:saveSetting("wifi_enable_action", saved)
        end
    end
    if not ok then logger.warn("Shisho: connecting behind the sleep screen failed:", connected) end
    -- "Connecting to Wi-Fi…" can sit under "Connected to network…".
    for __ = 1, CLOSE_AT_MOST do
        local left = UIManager:getTopmostVisibleWidget()
        if not left or left == top or not (getmetatable(left) and getmetatable(left).__index == InfoMessage) then
            break
        end
        UIManager:close(left)
    end
    self:settleAttempt(attempt, ok and connected and true or false, true)
end

-- wifiWasOn is KOReader's note that Wi-Fi was on, which it uses to turn
-- Wi-Fi back on as the device wakes. Turning Wi-Fi on sets it, and a failed
-- connection clears it.
function Shisho:wifiWasOn()
    return { setting = G_reader_settings:isTrue("wifi_was_on"), manager = NetworkMgr.wifi_was_on }
end


-- documentHash is the open book's document hash, as KOReader keeps it.
function Shisho:documentHash()
    local doc_settings = self.ui and self.ui.document and self.ui.doc_settings
    return doc_settings and doc_settings:readSetting("partial_md5_checksum")
end

-- currentPlace is where the reader is in the open book, in the form
-- KOReader's progress sync sends: an XPointer, or the 1-based page.
function Shisho:currentPlace()
    local ui = self.ui
    if not (ui and ui.document) then return nil end
    local view = ui.document.info.has_pages and ui.paging or ui.rolling
    if not view then return nil end
    return {
        progress = tostring(view:getLastProgress()),
        percentage = Math.roundPercent(view:getLastPercent()),
    }
end

-- showing is whether progress, a pulled XPointer, is on the page showing.
-- A page-based document's progress is its page, which Positions.decide compares
-- as it is.
function Shisho:showing(progress)
    local document = self.ui and self.ui.document
    if type(progress) ~= "string" or not document or document.info.has_pages then return false end
    -- crengine finds no page for an XPointer that's not in this copy.
    local ok, shown = pcall(document.isXPointerInCurrentPage, document, progress)
    return ok and shown == true
end

-- recordPosition journals the open book's place, timed by the last page
-- turn, for every signed-in server.
function Shisho:recordPosition(flush)
    if #self.state:enabledServers() == 0 or not self.last_page_turn then return end
    local document, place = self:documentHash(), self:currentPlace()
    if not document or not place then return end
    if self.journal:recordPosition(document, place.progress, place.percentage, self.last_page_turn) and flush then
        self.state:flush()
    end
end

-- goToPosition goes to a pulled position: its XPointer or page, or, for
-- one with only a percentage (ADR 0017), that far through the book. It saves
-- where the reader was first, as KOReader's own Go to page does, so
-- KOReader's Back returns there.
function Shisho:goToPosition(position)
    local link = self.ui.link
    if link and type(link.addCurrentLocationToStack) == "function" then link:addCurrentLocationToStack() end
    local progress = position.progress
    if not progress then
        self.ui:handleEvent(Event:new("GotoPercent", (tonumber(position.percentage) or 0) * 100))
    elseif self.ui.document.info.has_pages then
        self.ui:handleEvent(Event:new("GotoPage", tonumber(progress)))
    else
        self.ui:handleEvent(Event:new("GotoXPointer", progress))
    end
end

-- pullOpenBook asks the enabled servers for the open book's position
-- (Sync.pullsFrom), and goes to the newest, asks, or leaves it, by the
-- settings. It returns what it decided, and whether any server it asked
-- answered, or nil when it asked none. With defer, it does nothing yet and
-- also returns what does it, for after a sync.
function Shisho:pullOpenBook(interactive, defer)
    local document = self:documentHash()
    local here = self:currentPlace()
    if not document or not here then return end
    local candidates = {}
    local reached
    local asks = { mode = self:wifiSyncMode(), interactive = interactive, now = os.time() }
    for __, server in ipairs(self.state:enabledServers()) do
        if Sync.pullsFrom(server, asks) then
            local client = Client.new(server.url, self.stamps.version, server.username, server.credential,
                not interactive and Client.BACKGROUND or nil)
            local status, body, headers = client:pull({ document })
            Responses.note(server, status, body, headers)
            reached = reached or status ~= nil
            -- A server out of reach is left out of the next checks for a
            -- while, and one that answers is back in (Sync.pullsFrom).
            Sync.notePull(server, status ~= nil, os.time())
            if status == 200 and type(body) == "table" and type(body.positions) == "table" then
                for __, position in ipairs(body.positions) do
                    if position.document == document then table.insert(candidates, position) end
                end
            end
        end
    end
    self.state:flush()
    -- Pulled after a sync, or alone, the place is checked now. One pulled
    -- before a sync is checked once the sync ends (checkForNewerPlace).
    if reached ~= nil and not defer then self.place_checked_at = os.time() end
    local remote = Positions.newest(candidates)
    here.at = Positions.localInstant(self.journal:lastPositionAt(document), self.last_page_turn)
    here.showing = remote ~= nil and self:showing(remote.progress)
    -- A check on waking or opening weighs the other place against where the
    -- reader was as it began, and pages turned since make it ask, not jump.
    if not interactive and self.check_turns ~= nil then
        here.at = self.check_at
        here.moved = (self.page_turns or 0) > self.check_turns
    end
    -- A question still asking from an earlier check, as before the device
    -- slept, is out of date once another device's place comes back, whatever
    -- this one decides. This device's own place, as at a Sync now right
    -- after a check, says nothing new about it.
    if remote and not remote.own then closePlaceBox() end
    local action, direction = Positions.decide(remote, here, self.state:get("settings"))
    if action == "ignore" then return action, reached end
    local percent = Math.round((tonumber(remote.percentage) or 0) * 100)
    local source = remote.source or _("another reader")
    local text = T(_("Go to %1% from %2? It's newer than your place on this device."), percent, source)
    if direction == "older" then
        text = T(_("Go back to %1% from %2? It's older than your place on this device."), percent, source)
    end
    local function ask()
        local box
        local function answered()
            if shared.place_box == box then shared.place_box = nil end
        end
        box = ConfirmBox:new{
            text = text,
            ok_text = _("Go"),
            ok_callback = function()
                answered()
                self:goToPosition(remote)
            end,
            cancel_callback = answered,
        }
        shared.place_box = box
        UIManager:show(box)
    end
    -- A jump asks instead while this device's own place hasn't gone out,
    -- as when the sync before it failed (Positions.afterSync).
    local function apply()
        if Positions.afterSync(action, self.journal:holdsPosition(document)) == "jump" then
            self:goToPosition(remote)
            self:notify(T(_("Went to %1% from %2."), percent, source), 3)
        else
            ask()
        end
    end
    if defer then return action, reached, apply end
    apply()
    return action, reached
end

-- Statuses and Ratings ---------------------------------------------------------
-- KOReader fires no event when a book's status or Rating changes, so each
-- sync compares the books' sidecars with what was last synced
-- (shisho/summaries). While a book is open, the plugin also watches its
-- status and stars, so a book finished at the end-of-book prompt or in Book
-- status goes with the moment it happened, not just the day.

-- openSummary is the open book's summary, as KOReader holds it in memory.
function Shisho:openSummary()
    local doc_settings = self.ui and self.ui.document and self.ui.doc_settings
    return doc_settings and Summaries.read(doc_settings:readSetting("summary"))
end

-- observeStatus notes when the open book's status or stars changed since it
-- opened, or since it was last looked at.
function Shisho:observeStatus()
    if not self.reader_ready then return end
    local document, now = self:documentHash(), self:openSummary()
    if not document or not now then return end
    local before = self.open_status
    self.open_status = now
    if Summaries.observe(self.summaries:seen(), document, before, now, os.time()) then
        self.summaries:flush()
    end
end

-- onEndOfBook looks at the status once KOReader has handled the end of the
-- book, which marks it finished when set to.
function Shisho:onEndOfBook()
    UIManager:nextTick(function() self:observeStatus() end)
end

-- hashOf is a book file's document hash: the one its sidecar records, as
-- KOReader computed it when the book was first opened, or else its own.
function Shisho:hashOf(path)
    return (self:readSidecar(path)) or util.partialMD5(path)
end

-- refreshHashes brings the index of book files on the device up to date
-- when it's due (HashIndex.due), and reports whether it scanned.
function Shisho:refreshHashes(interactive, while_reading)
    local now = os.time()
    if not HashIndex.due(self.hashes:scannedAt(), now, interactive, while_reading) then return false end
    local roots = HashIndex.roots{
        storage = Device.home_dir,
        home = G_reader_settings:readSetting("home_dir"),
        download = G_reader_settings:readSetting("download_dir"),
        ereader = Device:isKobo() or Device:isKindle() or Device:isPocketBook() or Device:isCervantes() or Device:isRemarkable(),
    }
    if #roots == 0 then return false end
    local ok, err = pcall(function()
        self.hashes:refresh(HashIndex.scan(roots), function(path) return self:hashOf(path) end, now)
    end)
    if not ok then
        logger.warn("Shisho: indexing books failed:", err)
        return false
    end
    self.hashes:flush()
    return true
end

-- readSidecar returns the document hash a book's sidecar records and its
-- summary, reading a sidecar again only once it changed on disk.
function Shisho:readSidecar(path)
    local sidecar = DocSettings:findSidecarFile(path)
    if not sidecar then return nil, nil end
    local attr = lfs.attributes(sidecar) or {}
    self.sidecars = self.sidecars or {}
    local cached = self.sidecars[path]
    if not cached or cached.sidecar ~= sidecar or cached.mtime ~= attr.modification or cached.size ~= attr.size then
        local doc_settings = DocSettings:open(path)
        cached = {
            sidecar = sidecar,
            mtime = attr.modification,
            size = attr.size,
            recorded = doc_settings:readSetting("partial_md5_checksum"),
            summary = doc_settings:readSetting("summary"),
        }
        self.sidecars[path] = cached
    end
    return cached.recorded, cached.summary
end

-- localBooks is every book whose status and Rating sync
-- (Summaries.localBooks). With read_index false, as in a sync while reading,
-- the sidecars of books only the hash index found are left unread.
function Shisho:localBooks(read_index)
    local open
    if self.ui and self.ui.document and self.ui.doc_settings then
        open = {
            path = self.ui.document.file,
            recorded = self.ui.doc_settings:readSetting("partial_md5_checksum"),
            summary = self.ui.doc_settings:readSetting("summary"),
        }
    end
    local history = {}
    for __, item in ipairs(require("readhistory").hist) do
        if item.file and not item.dim then table.insert(history, item.file) end
    end
    return Summaries.localBooks{
        open = open,
        history = history,
        index = self.hashes:files(),
        read = function(path) return self:readSidecar(path) end,
        read_index = read_index,
    }
end

-- writeSummary writes what a server sent into a book's sidecar, as
-- KOReader's file manager does when it marks a book: a book never opened
-- gets a sidecar. It's written whole (Files.writeSidecar), since the file
-- browser's cover extraction may be reading it from another process.
function Shisho:writeSummary(book, write)
    local open = self.ui and self.ui.document and self.ui.document.file == book.path
    -- A book deleted since the index last saw it gets no sidecar.
    if not open and lfs.attributes(book.path, "mode") ~= "file" then return end
    local doc_settings = open and self.ui.doc_settings or DocSettings:open(book.path)
    local summary = Summaries.written(doc_settings:readSetting("summary"), write, os.date("%Y-%m-%d"))
    doc_settings:saveSetting("summary", summary)
    Files.writeSidecar(doc_settings)
    if self.sidecars then self.sidecars[book.path] = nil end
    book.current = Summaries.read(summary)
    self.summaries_written = true
    if open then
        -- Written by the server, not changed by the reader.
        self.open_status = book.current
    end
    local ok, BookList = pcall(require, "ui/widget/booklist")
    if ok and BookList.setBookInfoCacheProperty then
        if write.status then BookList.setBookInfoCacheProperty(book.path, "status", summary.status) end
        if write.rating then BookList.setBookInfoCacheProperty(book.path, "rating", summary.rating or 0) end
    end
end

-- pullStates pulls the statuses and Ratings server says the device should
-- hold, and writes them to books' sidecars (Summaries.applyTo).
function Shisho:pullStates(server, client, store, books)
    return Sync.pullStates{
        server = server,
        store = store,
        documents = Summaries.documents(books),
        post = function(payload) return client:pullStates(payload) end,
        write = function(pulled, outright)
            local book = books[pulled.document]
            if not book then return end
            local write = Summaries.applyTo(store, pulled, book, outright, History.unsent(server))
            if write then self:writeSummary(book, write) end
        end,
    }
end

-- Daily sync ------------------------------------------------------------------
-- While KOReader is awake, a timer runs daily sync. While the device sleeps,
-- a wake-up alarm does, on a device that has them (Kobo, some Kindles): it
-- wakes, the plugin syncs, and KOReader puts it back to sleep.

function Shisho:dailySettings()
    return Daily.settings(self.state:get("settings"))
end

-- dailyLastRun is the time daily sync last ran for, kept in the state so a
-- restart can't run one day's sync twice.
function Shisho:dailyLastRun()
    return self.state:get("daily_last_run")
end

-- scheduleDaily sets the timer for daily sync's next run. It keeps running
-- while the device shows its sleep screen without sleeping, as some Kobos
-- do while charging, where the wake-up alarm never goes off.
function Shisho:scheduleDaily()
    if self.daily_task then UIManager:unschedule(self.daily_task) end
    local now = os.time()
    local seconds = Daily.secondsToNext(self.state:get("settings"), #self.state:enabledServers(), now, self:dailyLastRun())
    if not seconds then return end
    local target = now + seconds
    self.daily_task = function() self:runDailySync(target) end
    UIManager:scheduleIn(seconds, self.daily_task)
end

-- armDailyWakeup sets the wake-up alarm for daily sync's next run as the
-- device goes to sleep, since a timer doesn't run while it's asleep. It sets
-- none when waking couldn't sync.
function Shisho:armDailyWakeup()
    self:removeDailyWakeup()
    if not Device.wakeup_mgr then return end
    local now = os.time()
    -- The alarm wakes the device behind the sleep screen.
    local seconds = Daily.alarmIn(self.state:get("settings"), #self.state:enabledServers(),
        self:wifiTurnsOnByItself("asleep"), now, self:dailyLastRun())
    if not seconds then return end
    local target = now + seconds
    self.daily_wakeup = function() self:runDailySync(target) end
    Device.wakeup_mgr:addTask(seconds, self.daily_wakeup)
end

function Shisho:removeDailyWakeup()
    if Device.wakeup_mgr and self.daily_wakeup then
        Device.wakeup_mgr:removeTasks(nil, self.daily_wakeup)
    end
end

function Shisho:onResume()
    -- Wi-Fi a sync behind the sleep screen turned on is off again by now, so
    -- a connection announced from here on is a new one, as KOReader's
    -- Restore Wi-Fi connection on resume makes, and checks as usual
    -- (onNetworkConnected).
    shared.background_until = nil
    -- KOReader's own reconnect, if it makes one, is a new one.
    shared.reconnect = newReconnect()
    self:removeDailyWakeup()
    self:scheduleDaily()
    -- After the rest of KOReader hears of the wake, so its own Restore
    -- Wi-Fi connection on resume has started by then.
    UIManager:nextTick(function() self:onWake() end)
end

-- onWake syncs as the device wakes (Sync.onWake): on Wi-Fi that's already
-- connected, or with the last choice of the setting, on Wi-Fi it turns on,
-- checking the open book for a newer place.
-- WAKE_LOOK_AGAIN is how many seconds apart the wake looks whether the
-- sleep screen is gone, in case KOReader closes it without announcing it.
local WAKE_LOOK_AGAIN = 10

function Shisho:onWake()
    if self.closed then return end
    if self.wake_task then UIManager:unschedule(self.wake_task) end
    self.wake_waiting = nil
    local servers = self.state:enabledServers()
    local reading = self:reading()
    -- Whether Wi-Fi reaches the internet is a lookup, which the sleep screen
    -- still being up makes moot.
    local sleep_screen = Device.screen_saver_mode and true or false
    local koreader_restores = Wifi.koreaderRestores(self:wifiFacts("away"))
    local checked_recently = Sync.checkedRecently(self:lastCheck(), os.time())
    local action = Sync.onWake{
        mode = self:wifiSyncMode(),
        syncable = #Sync.syncable(servers),
        online = not sleep_screen and #servers > 0 and NetworkMgr:isConnected() and NetworkMgr:isOnline() or false,
        koreader_restores = koreader_restores,
        checked_recently = checked_recently,
        wifi_turns_on = self:wifiTurnsOnByItself("away"),
        wifi_failed_recently = self:wifiFailedRecently(),
        sleep_screen = sleep_screen,
    }
    -- Where the reader is now is what another device's place is weighed
    -- against, whatever they do before the check answers. KOReader's own
    -- connection at wake checks too (onNetworkConnected).
    if reading and (action or (koreader_restores and not checked_recently)) then self:beginCheck() end
    if action == "later" then
        -- KOReader keeps the sleep screen up until a tap, or for a while, and
        -- announces when it closes it (onOutOfScreenSaver), though not on
        -- every path, so the wake also looks again now and then.
        self.wake_waiting = true
        self.wake_task = self.wake_task or function() self:onWake() end
        UIManager:scheduleIn(WAKE_LOOK_AGAIN, self.wake_task)
        return
    end
    if action == "sync" then
        self:checkForNewerPlace(reading)
    elseif action then
        self:checkWhileAway(reading)
    end
end

function Shisho:onOutOfScreenSaver()
    -- KOReader announces it before it notes the sleep screen is gone.
    if self.wake_waiting then UIManager:nextTick(function() self:onWake() end) end
end

-- beginCheck notes where the reader is as a check for a newer place begins:
-- the page turns so far, and when they were last somewhere new, so a place
-- from another device is weighed against that, and pages turned before the
-- check answers turn a jump into a question (Positions.decide). A check
-- under way keeps its start.
function Shisho:beginCheck()
    if self.check_turns ~= nil then return end
    self.check_turns = self.page_turns or 0
    local document = self:documentHash()
    self.check_at = document and Positions.localInstant(self.journal:lastPositionAt(document), self.last_page_turn)
end

function Shisho:endCheck()
    self.check_turns, self.check_at = nil, nil
end

-- reading reports whether a book is open in this plugin's reader.
function Shisho:reading()
    return self.reader_ready and self:documentHash() ~= nil or false
end

-- lastCheck is Sync.lastCheck for this plugin. KOReader opens a new reader,
-- and so a new plugin, for each book, so the place it pulled is the open
-- book's.
function Shisho:lastCheck()
    return Sync.lastCheck(self:reading(), self.place_checked_at, self.synced_at)
end

--[[--
checkForNewerPlace syncs and, with a book open, checks it for a newer place,
as waking or opening a book does. Unless full, as when Wi-Fi comes on, it's
a sync while reading, which leaves the device's folders alone, so it doesn't
hold up the person picking the device up. Only a check that couldn't reach
any server says so (Sync.saysUnreached); otherwise only a place under Ask
shows.

The place is pulled before the sync, which sends pages turned since the
check began and would make this device's place the server's newest, hiding
the other device's. What it decides is done after the sync, so a jump
doesn't replace this device's own place before it's sent.
]]
function Shisho:checkForNewerPlace(reading, full)
    checkWindowUse()
    local reached, apply
    if reading then
        local pulled, result
        pulled, result, reached, apply = pcall(self.pullOpenBook, self, false, true)
        if not pulled then
            logger.warn("Shisho: pulling the position failed:", result)
            reached, apply = nil, nil
        end
    end
    self:syncAll(false, false, not full, reading)
    if reached ~= nil then self.place_checked_at = os.time() end
    self:endCheck()
    noteWindowUse()
    if apply then
        local ok, err = pcall(apply)
        if not ok then logger.warn("Shisho: going to the pulled position failed:", err) end
    end
    if Sync.saysUnreached(self:wifiSyncMode(), reading, reached) then self:notify(UNREACHED, 5) end
end

--[[--
checkWhileAway runs checkForNewerPlace on Wi-Fi it turns on in the
background (goOnline), or on KOReader's own connection at wake. Wi-Fi it
turned on goes off once the check is done, except at a wake in the file
browser, where it's held for a book opened soon after (Sync.holdsAfterWake).
]]
function Shisho:checkWhileAway(reading)
    self:goOnline("away", function() self:checkForNewerPlace(reading) end, "check", {
        hold = Sync.holdsAfterWake(reading),
        check = true,
        on_failed = function()
            self:endCheck()
            if Sync.saysUnreached(self:wifiSyncMode(), reading, false) then self:notify(UNREACHED, 5) end
        end,
    })
end

function Shisho:onCloseWidget()
    self.closed = true
    if self.wake_task then UIManager:unschedule(self.wake_task) end
    -- Its Go would jump in a reader that's gone.
    closePlaceBox()
    if self.daily_task then UIManager:unschedule(self.daily_task) end
    -- What this plugin waits for must not write its state over the state of
    -- the plugin in the file browser or reader that opens next.
    self:cancelAttempt()
end

--[[--
runDailySync runs the daily sync due at target, once: the timer and the
wake-up alarm both aim at it, and whichever goes first claims it. Behind the
sleep screen, woken by the alarm or on a device that didn't sleep, it has
the moment before KOReader puts the device back to sleep, so it waits for
Wi-Fi and syncs before returning, turns Wi-Fi off, and leaves nothing on the
screen. Awake, it syncs as any sync while away does. Neither pulls a
position: no one is there to answer a question. Then it sets the next day's.
]]
function Shisho:runDailySync(target)
    if Daily.claim(target, self:dailyLastRun()) then
        self.state:set("daily_last_run", target)
        self.state:flush()
        self:syncWhileAway(true)
    end
    -- After KOReader removes the alarm that ran this, so the new one stays.
    UIManager:nextTick(function()
        if Device.screen_saver_mode then self:armDailyWakeup() end
        self:scheduleDaily()
    end)
end

function Shisho:showDailyTime()
    local daily = self:dailySettings()
    UIManager:show(DateTimeWidget:new{
        hour = daily.hour,
        min = daily.min,
        title_text = _("Daily sync time"),
        ok_text = _("Set time"),
        callback = function(time)
            self:saveSettings{ daily_sync_hour = time.hour, daily_sync_min = time.min }
        end,
    })
end

-- Syncing -----------------------------------------------------------------------

local STATISTICS_OFF = _("Reading statistics are off in KOReader, so reading time won't sync. Positions still do.")

function Shisho:settings()
    return Positions.settings(self.state:get("settings"))
end

-- wifiSyncMode is when the plugin turns Wi-Fi on to sync (Sync.mode).
function Shisho:wifiSyncMode()
    return Sync.mode(self.state:get("settings"))
end

function Shisho:saveSetting(key, value)
    self:saveSettings{ [key] = value }
end

-- saveSettings saves the settings in values and sets daily sync's timer
-- from them.
function Shisho:saveSettings(values)
    local saved = self.state:get("settings")
    if type(saved) ~= "table" then
        saved = {}
        self.state:set("settings", saved)
    end
    for key, value in pairs(values) do saved[key] = value end
    self.state:flush()
    self:scheduleDaily()
end

-- flushStatistics asks the statistics plugin to write the pages it still
-- holds in memory, since the plugin's sleep handler can run before its own.
function Shisho:flushStatistics()
    local statistics = self.ui and self.ui.statistics
    if statistics and statistics.insertDB then
        local ok, err = pcall(statistics.insertDB, statistics)
        if not ok then logger.warn("Shisho: flushing statistics failed:", err) end
    end
end

function Shisho:statisticsPath()
    return DataStorage:getSettingsDir() .. "/statistics.sqlite3"
end

function Shisho:statisticsEnabled()
    return Statistics.enabled(G_reader_settings:readSetting("statistics"), G_reader_settings:readSetting("plugins_disabled"))
end

--[[--
syncAll sends every signed-in server what it hasn't acknowledged, then pulls
the open book's position, except when going to sleep. One server failing
doesn't stop the others. A server that needs a new sign-in keeps everything
queued until it gets one. Interactive, from Sync now, it says how it went.
It returns what went wrong, and, when it pulled a place, whether any server
answered. With skip_pull, it pulls nothing, as for a check that pulled first.
]]
function Shisho:syncAll(interactive, going_to_sleep, while_reading, skip_pull)
    if self.syncing then return end
    if #self.state:servers() == 0 then
        if interactive then
            self:showSignIn(self.stamps.pairing and self.stamps.pairing.server_url or "",
                _("Sign in to a Shisho server to sync."))
        end
        return
    end
    if #self.state:enabledServers() == 0 then
        if interactive then self:notify(NONE_ENABLED) end
        return
    end
    self.syncing = true
    self.pages_since_sync = 0
    local ok, problems, statistics_on, synced = pcall(self.syncServers, self, interactive, while_reading, going_to_sleep)
    self.syncing = false
    self.synced_at = os.time()
    if self.summaries_written then
        -- The file browser, History, and Collections show the statuses and
        -- stars written, as they do after KOReader's own Book information.
        self.summaries_written = nil
        UIManager:broadcastEvent(Event:new("BookMetadataChanged"))
    end
    if not ok then
        logger.warn("Shisho: syncing failed:", problems)
        problems, statistics_on, synced = { _("Couldn't sync. Try again later.") }, true, {}
    end
    local reached
    if not going_to_sleep and not skip_pull then
        local pulled, result
        pulled, result, reached = pcall(self.pullOpenBook, self, interactive)
        if not pulled then logger.warn("Shisho: pulling the position failed:", result) end
        -- The sync ends with its pull, however long that took, so the check
        -- it makes stands from here (Sync.lastCheck).
        self.synced_at = os.time()
    end
    if interactive then
        local lines = {}
        if #problems == 0 then
            table.insert(lines, _("Synced with Shisho."))
        else
            for __, problem in ipairs(problems) do table.insert(lines, problem) end
        end
        -- Each server that synced says how many books wait to be linked
        -- there, even when another server failed.
        for __, server in ipairs(synced) do
            local unlinked = tonumber(server.unlinked) or 0
            if unlinked > 0 then
                table.insert(lines, T(N_("1 book on %2 is waiting to be linked on the Device's page there.",
                    "%1 books on %2 are waiting to be linked on the Device's page there.", unlinked),
                    unlinked, Urls.label(server.url)))
            end
        end
        if not statistics_on then
            table.insert(lines, STATISTICS_OFF)
        end
        self:notify(table.concat(lines, "\n"), #problems == 0 and statistics_on and 3 or nil)
    end
    return problems, reached
end

-- syncServers runs the sync for each signed-in server, returning what went
-- wrong, whether statistics is on, and the servers that synced. A sync while reading leaves out a
-- server that just failed, and doesn't walk the device's folders or read the
-- sidecars of books only they hold. A server still asking whether to send
-- history waits for the answer. Unless going to sleep, a long history shows
-- how far it got.
function Shisho:syncServers(interactive, while_reading, going_to_sleep)
    self:observeStatus()
    self:recordPosition(false)
    local scanned = self:refreshHashes(interactive, while_reading)
    local books = self:localBooks(scanned)
    local statistics_on = self:statisticsEnabled()
    local read_pages
    if statistics_on then
        self:flushStatistics()
        local path = self:statisticsPath()
        read_pages = function(cursor, limit) return Statistics.read(path, cursor, limit) end
        for __, server in ipairs(Sync.checkStatistics(self.state, path)) do
            logger.info("Shisho: statistics rows changed under the places kept for", server.url,
                "; reading on after row", server.stats_cursor.rowid)
        end
    end
    local problems, synced = {}, {}
    local plans = {}
    for __, server in ipairs(self.state:enabledServers()) do
        local label = Urls.label(server.url)
        if server.needs_login then
            table.insert(problems, T(_("%1 needs a new sign-in."), label))
        elseif server.asking_history then
            logger.dbg("Shisho: waiting to hear whether to send history:", server.url)
        elseif while_reading and Sync.backingOff(server, os.time()) then
            logger.dbg("Shisho: leaving out a server that just failed:", server.url)
        else
            local store = self.summaries:server(server.url)
            table.insert(plans, {
                server = server,
                label = label,
                client = Client.new(server.url, self.stamps.version, server.username, server.credential,
                    not interactive and Client.BACKGROUND or nil),
                store = store,
                changes = Summaries.collect(store, books, {
                    signed_in_day = State.signedInDay(server, os.date("%Y-%m-%d")),
                    today = os.date("%Y-%m-%d"),
                    seen = self.summaries:seen(),
                }),
                history = server.history and History.events(store, books) or nil,
            })
        end
    end

    -- Each server says what it knows of the books with data waiting, so a
    -- book goes to the servers that recognize it, and as unrecognized only
    -- once every server has answered that none does (ADR 0017).
    local statistics = statistics_on and self:statisticsPath()
    local documents = self.recognition:waiting(plans, {
        statistics = statistics and function(server) return Statistics.documents(statistics, server.stats_cursor) end,
        journal = function(url) return self.journal:pending(url) end,
    })
    self.recognition:noteSeen(documents, self.recognition:beginRound())
    for __, plan in ipairs(plans) do
        local ok, outcome = pcall(Sync.lookUp, {
            server = plan.server,
            recognition = self.recognition,
            documents = documents,
            post = function(batch) return plan.client:lookup(batch) end,
        })
        if not ok then
            logger.warn("Shisho: looking books up failed:", outcome)
            outcome = "error"
        end
        plan.looked_up = outcome
    end
    self.recognition:flush()
    local enabled = self.state:enabledServers()
    -- Where each book in the hash index is, worked out once for the books
    -- this sync describes (aboutBook).
    local paths
    local function pathOf(document)
        if not paths then
            paths = {}
            for file, entry in pairs(self.hashes:files()) do
                if paths[entry.hash] == nil then paths[entry.hash] = file end
            end
        end
        return paths[document]
    end

    for __, plan in ipairs(plans) do
        local server, client, store, label = plan.server, plan.client, plan.store, plan.label
        -- After the lookups, so a book restored on the Device's page since
        -- the last sync counts as held.
        if plan.history then
            plan.history = History.withResent(plan.history, server, books, self.recognition)
        end
        -- A sync while reading or going to sleep sends history a little
        -- at a time, so it holds up neither, and shows no progress.
        local busy = while_reading or going_to_sleep
        local progress
        if read_pages and not busy and plan.looked_up == "ok" then
            progress = self:historyProgress(server)
        end
        local ok, outcome = true, plan.looked_up
        if outcome == "ok" then
            ok, outcome = pcall(Sync.run, {
                state = self.state,
                journal = self.journal,
                server = server,
                read_pages = read_pages,
                post = function(payload) return client:upload(payload) end,
                changes = plan.changes,
                store = store,
                history = plan.history,
                progress = progress,
                history_batches = busy and Sync.HISTORY_WHILE_BUSY or nil,
                recognition = self.recognition,
                servers = enabled,
                documents = documents,
                about = function(document) return self:aboutBook(document, books, pathOf) end,
                read_document = read_pages and function(document, from, through)
                    return Statistics.readDocument(self:statisticsPath(), document, from, through)
                end or nil,
            })
        end
        self:closeHistoryProgress()
        if ok and outcome == "ok" then
            ok, outcome = pcall(self.pullStates, self, server, client, store, books)
        end
        self.summaries:flush()
        self.recognition:flush()
        if not ok then
            logger.warn("Shisho: syncing failed:", outcome)
            outcome = "error"
        end
        Sync.noteOutcome(server, outcome, os.time())
        if outcome == "ok" then table.insert(synced, server) end
        if outcome == "needs_login" then
            table.insert(problems, T(_("%1 needs a new sign-in."), label))
        elseif outcome ~= "ok" then
            table.insert(problems, T(_("Couldn't sync with %1: %2"), label, Responses.message(outcome, nil, server.info)))
        end
    end
    self.state:flush()
    return problems, statistics_on, synced
end

-- aboutBook is what KOReader knows of the book document
-- (Recognition.about), from statistics, and from its sidecar when the
-- plugin knows where the book is: in books, or else pathOf(document), from
-- the hash index.
function Shisho:aboutBook(document, books, pathOf)
    local stats = self:statisticsEnabled() and Statistics.book(self:statisticsPath(), document) or nil
    local path = books[document] and books[document].path or pathOf(document)
    local props
    if path then
        local ok, value = pcall(function()
            return DocSettings:findSidecarFile(path) and DocSettings:open(path):readSetting("doc_props") or nil
        end)
        if ok then props = value end
    end
    return Recognition.about(stats, path, props)
end

-- historyRows is how many rows of server's history are still to go.
function Shisho:historyRows(server)
    if not History.rowsPending(server) then return 0 end
    return Statistics.count(self:statisticsPath(), server.stats_cursor, server.history.through)
end

-- historyProgress shows how far sending server's history got, when more
-- than a batch of it is to go and someone's there to see it, and returns
-- what Sync.run tells as it goes.
function Shisho:historyProgress(server)
    if self:inBackgroundSync() or Device.screen_saver_mode then return nil end
    local total = self:historyRows(server)
    if total <= Sync.BATCH then return nil end
    local label = Urls.label(server.url)
    local function show(sent)
        self:closeHistoryProgress()
        self.history_message = InfoMessage:new{
            text = T(_("Sending your reading history to %1: %2 of %3 pages."), label, sent, total),
        }
        UIManager:show(self.history_message)
        UIManager:forceRePaint()
    end
    show(0)
    return show
end

function Shisho:closeHistoryProgress()
    if self.history_message then
        UIManager:close(self.history_message)
        self.history_message = nil
    end
end

-- Menu -------------------------------------------------------------------------

function Shisho:serverMenu(server)
    local items = {
        {
            text = _("Enabled"),
            help_text = _("Sync with this server. Turn it off for a server you can't always reach, such as one on your own computer: the plugin then doesn't contact it at all, so it never waits on it, doesn't offer its plugin updates, and keeps nothing waiting for it. Turned on again, it gets the reading time KOReader recorded in the meantime, but not places from while it was off."),
            checked_func = function() return self.state:isEnabled(server) end,
            keep_menu_open = true,
            callback = function()
                self.state:setEnabled(server.url, not self.state:isEnabled(server))
                self.journal:prune()
                self.state:flush()
                self:scheduleDaily()
            end,
        },
    }
    if server.last_synced then
        table.insert(items, {
            text = T(_("Last synced %1"), os.date("%Y-%m-%d %H:%M", server.last_synced)),
            enabled = false,
            help_text = _("When the plugin last sent this server your reading time, places, statuses, and Ratings."),
        })
    end
    table.insert(items, {
        text = _("Sign in again"),
        help_text = _("Sign in to this server again with a new pairing code from the Device's page in Shisho, or with the Device's password. Use it after regenerating the Device's password. Everything waiting to sync is kept and sent once you're signed in."),
        keep_menu_open = true,
        callback = function() self:showSignIn(server.url) end,
    })
    table.insert(items, {
        text = _("Add to OPDS catalog"),
        help_text = _("Add this server's catalog to KOReader's OPDS catalog list, signed in as this Device, so you can browse and download its books under Search > OPDS catalog. Signing in adds it already; use this if the entry went missing or you removed it. An entry already there for the server keeps its name and gets this Device's sign-in."),
        keep_menu_open = true,
        callback = function() self:addCatalog(server) end,
    })
    -- A disabled server isn't synced, so it couldn't go at once.
    if not server.disabled and History.sendable(server) then
        table.insert(items, {
            text = _("Send reading history"),
            help_text = _("Send this server the reading history KOReader recorded before you signed in to it, as first sign-in offers: your reading time on the days it happened, and your books' statuses and stars where Shisho has none. Reading time that already synced since you signed in isn't added again."),
            keep_menu_open = true,
            callback = function() self:sendHistoryLater(server) end,
        })
    end
    if not server.disabled and History.resendable(server) then
        table.insert(items, {
            text = _("Send reading history again"),
            help_text = _("Send this server every reading session KOReader recorded again, with the statuses and stars of the books it lists as unrecognized. Shisho takes in only what it doesn't already have, so nothing is counted twice and nothing you linked changes. Use it after restoring a book whose reading history you deleted on the Device's page."),
            keep_menu_open = true,
            callback = function() self:sendHistoryAgain(server) end,
        })
    end
    if not server.disabled and Versions.reinstallable(self:installed(), self.state:servers(), server.url) then
        table.insert(items, {
            text = _("Reinstall plugin from this server"),
            help_text = _("Install the plugin this server serves, even an older version, and restart KOReader. Automatic updates then come from this server for builds of the same version."),
            keep_menu_open = true,
            callback = function()
                self:goOnline("tapped", function() self:installFrom(server.url) end)
            end,
        })
    end
    table.insert(items, {
        text = _("Remove server"),
        help_text = _("Stop syncing with this server. This removes only the plugin's sign-in for it and what was waiting to go to it. KOReader's books, statistics, and OPDS catalog stay."),
        keep_menu_open = true,
        callback = function(touchmenu_instance)
            UIManager:show(ConfirmBox:new{
                text = T(_("Stop using %1? This removes only the plugin's own sign-in for it. KOReader's books, statistics, and OPDS catalog stay."), Urls.label(server.url)),
                ok_text = _("Remove"),
                ok_callback = function()
                    Sync.removeServer{
                        url = server.url, state = self.state, journal = self.journal,
                        summaries = self.summaries, recognition = self.recognition,
                    }
                    self:scheduleDaily()
                    if touchmenu_instance then touchmenu_instance:backToUpperMenu() end
                end,
            })
        end,
    })
    return items
end

-- serverHelp says which Device a server's entry signs in as, when it last
-- synced, and what its status means.
function Shisho:serverHelp(server)
    local lines = { T(_("Signed in to %1 as the Device %2."), server.url, server.device_name or server.username or "?") }
    if server.last_synced then
        table.insert(lines, T(_("Last synced %1."), os.date("%Y-%m-%d %H:%M", server.last_synced)))
    else
        table.insert(lines, _("Not synced yet."))
    end
    if server.disabled then
        table.insert(lines, _("Disabled: the plugin doesn't sync with this server or check it for updates until you turn on Enabled under it."))
    elseif server.needs_login then
        table.insert(lines, _("Needs login: the server no longer accepts this sign-in, such as after the Device's password was regenerated. Everything waiting to sync stays on this device until you sign in again."))
    elseif server.update_required then
        table.insert(lines, _("Update required: the server no longer accepts this plugin. Install the update it offers."))
    end
    local history = self:historyRows(server)
    if history > 0 then
        table.insert(lines, T(_("Sending your reading history: %1 pages to go. It carries on at each sync."), history))
    end
    return table.concat(lines, "\n\n")
end

local POSITION_CHOICES = {
    { "prompt", _("Ask"), _("Ask before going to the other reader's place, naming where it came from. If you go, KOReader's Back returns to where you were.") },
    { "jump", _("Go there"), _("Go to the other reader's place without asking, and say so briefly. KOReader's Back returns to where you were.") },
    { "ignore", _("Ignore"), _("Stay where you are on this device.") },
}

-- positionMenu chooses what to do with a newer or older position.
function Shisho:positionMenu(key)
    local items = {}
    for __, choice in ipairs(POSITION_CHOICES) do
        table.insert(items, {
            text = choice[2],
            help_text = choice[3],
            radio = true,
            checked_func = function() return self:settings()[key] == choice[1] end,
            callback = function() self:saveSetting(key, choice[1]) end,
        })
    end
    return items
end

local HISTORY_CHOICES = {
    { "ask", _("Ask"), _("Ask at each first sign-in to a server whether to send it your reading history.") },
    { "send", _("Send"), _("Send your reading history to each server signed in to for the first time, without asking.") },
    { "skip", _("Don't send"), _("Send servers only what you read from sign-in on, without asking.") },
}

-- historyMenu chooses what first sign-in does about history.
function Shisho:historyMenu()
    local items = {}
    for __, choice in ipairs(HISTORY_CHOICES) do
        table.insert(items, {
            text = choice[2],
            help_text = choice[3],
            radio = true,
            checked_func = function() return History.setting(self.state:get("settings")) == choice[1] end,
            callback = function() self:saveSetting("send_history", choice[1]) end,
        })
    end
    return items
end

local WIFI_SYNC_CHOICES = {
    { "never", _("Never"), _("Don't turn Wi-Fi on for this: sync on Wi-Fi that's already on, and when you tap Sync now. It uses no battery of its own. Daily sync, when on, still turns Wi-Fi on once a day.") },
    { "sleep", _("When going to sleep, at most hourly"), _("Turn Wi-Fi on briefly when the device goes to sleep, sync, and turn Wi-Fi off again, so Shisho stays current even if you rarely use Wi-Fi. It does this at most once an hour, so short sittings don't turn Wi-Fi on every time. It uses some battery.") },
    { "sleep_and_wake", _("When going to sleep and waking"), _("For reading on several devices, such as this one and the Shisho app. Turns Wi-Fi on at every sleep to send your place, and at every wake and every book you open to check for a newer one, then turns it off again. On an e-reader that keeps Wi-Fi off, turning Wi-Fi on at every wake and every sleep can noticeably shorten battery life.") },
}

-- wifiSyncMenu chooses when the plugin turns Wi-Fi on to sync.
function Shisho:wifiSyncMenu()
    local items = {}
    for __, choice in ipairs(WIFI_SYNC_CHOICES) do
        local mode, help = choice[1], choice[3]
        table.insert(items, {
            text = choice[2],
            help_text_func = function()
                return mode == "never" and help or self:withWifiNote(help)
            end,
            radio = true,
            checked_func = function() return self:wifiSyncMode() == mode end,
            callback = function()
                self:saveSetting("wifi_sync", mode)
                if mode ~= "never" and self:wifiNote() then self:notify(self:wifiNote()) end
            end,
        })
    end
    return items
end

function Shisho:settingsMenu()
    return {
        {
            text = _("Turn Wi-Fi on to sync"),
            help_text = _("When the plugin turns Wi-Fi on by itself to sync. Whatever you choose, it syncs whenever Wi-Fi is already on, including when the device wakes, and Sync now turns Wi-Fi on when you tap it. Never by default."),
            sub_item_table = self:wifiSyncMenu(),
        },
        {
            text = _("Daily sync"),
            help_text_func = function()
                local text = self:withWifiNote(_("Sync once a day at the time below, turning Wi-Fi on for it and off again, so Shisho is current each morning without you doing anything. It uses a little battery once a day."))
                if Device.wakeup_mgr then
                    return text .. "\n\n" .. _("If the device is asleep then, it wakes up to sync and goes back to sleep. A device that's turned off doesn't sync.")
                end
                return text .. "\n\n" .. _("This device can't wake itself, so the sync happens only if KOReader is open and awake then.")
            end,
            checked_func = function() return self:dailySettings().enabled end,
            callback = function()
                local on = not self:dailySettings().enabled
                self:saveSetting("daily_sync", on)
                if on and self:wifiNote() then self:notify(self:wifiNote()) end
            end,
        },
        {
            text_func = function()
                local daily = self:dailySettings()
                return T(_("Daily sync time: %1"), Daily.label(daily.hour, daily.min))
            end,
            help_text = _("When daily sync runs each day, on this device's clock. 04:00 unless you change it."),
            enabled_func = function() return self:dailySettings().enabled end,
            keep_menu_open = true,
            callback = function() self:showDailyTime() end,
        },
        {
            text = _("Newer position from another reader"),
            help_text = _("What to do when a book is opened or the device wakes with Wi-Fi on, or after a sync, and another reader, such as the Shisho app or another device, was in the book more recently than this device: ask before going there, go there without asking, or ignore it. Asks by default."),
            sub_item_table = self:positionMenu("newer"),
        },
        {
            text = _("Older position from another reader"),
            help_text = _("What to do when another reader's place in the book is from before this device's: ask before going there, go there without asking, or ignore it. Ignored by default, so an old place never moves you back."),
            sub_item_table = self:positionMenu("older"),
            separator = true,
        },
        {
            text = _("Reading history on first sign-in"),
            help_text = _("Whether signing in to a server for the first time sends it the reading history KOReader recorded before: reading time on the days it happened, and books KOReader shows finished, On hold, or reading. Asks by default."),
            sub_item_table = self:historyMenu(),
            separator = true,
        },
        {
            text = _("Check for plugin update"),
            help_text = _("Ask your servers for a newer plugin now, turning Wi-Fi on if needed. The plugin also checks each time Wi-Fi comes on."),
            keep_menu_open = true,
            callback = function()
                if self:noneEnabled() then return end
                self:goOnline("tapped", function() self:checkForUpdate(true) end)
            end,
        },
        {
            text_func = function()
                return T(_("Plugin version %1"), self.stamps.version)
            end,
            help_text = _("The version of the Shisho KOReader plugin installed. Tap it to see its build."),
            keep_menu_open = true,
            callback = function()
                self:notify(T(_("Shisho KOReader plugin %1\nBuild %2"), self.stamps.version, self.stamps.hash:sub(1, 12)))
            end,
        },
    }
end

-- noneEnabled tells someone who turned every server off, before anything
-- turns Wi-Fi on for nothing.
function Shisho:noneEnabled()
    if #self.state:servers() > 0 and #self.state:enabledServers() == 0 then
        self:notify(NONE_ENABLED)
        return true
    end
    return false
end

function Shisho:addToMainMenu(menu_items)
    menu_items.shisho = {
        text = _("Shisho"),
        sorting_hint = "tools",
        sub_item_table_func = function()
            local items = {}
            if not self:statisticsEnabled() then
                -- One line of the menu holds only the gist; tapping it says the rest.
                table.insert(items, {
                    text = _("Reading time won't sync: statistics off"),
                    help_text = STATISTICS_OFF .. "\n\n" .. _("Turn them on under Tools > Reading statistics > Enabled."),
                    keep_menu_open = true,
                    separator = true,
                    callback = function() self:notify(STATISTICS_OFF) end,
                })
            end
            for __, server in ipairs(self.state:servers()) do
                local label = Urls.label(server.url)
                local status = Responses.serverStatus(server)
                table.insert(items, {
                    text = status and T("%1 (%2)", label, status) or label,
                    help_text_func = function() return self:serverHelp(server) end,
                    sub_item_table = self:serverMenu(server),
                })
            end
            table.insert(items, {
                text = _("Add a server"),
                help_text = _("Sign in to another Shisho server with a pairing code from a KOReader Device's page there. Each server syncs only the books it has."),
                keep_menu_open = true,
                separator = true,
                callback = function()
                    self:showSignIn(self.stamps.pairing and self.stamps.pairing.server_url or "")
                end,
            })
            table.insert(items, {
                text = _("Sync now"),
                help_text = T(_("Send your reading time, places, and books' statuses and Ratings to every enabled server now, and bring back statuses and Ratings changed in Shisho, turning Wi-Fi on if it's off, and check the open book for a newer place. Use it before switching to another device. To sync with a gesture or a tap instead, pick Shisho: Sync now in Settings > Taps and gestures > Gesture manager. The plugin also syncs on its own whenever Wi-Fi comes on, and while Wi-Fi is on, every %1 pages, when a book closes, and when the device goes to sleep."), Sync.PAGES_BETWEEN),
                keep_menu_open = true,
                callback = function() self:syncNow() end,
            })
            table.insert(items, {
                text = _("Settings"),
                help_text = _("Syncing on sleep and daily sync, what to do with places from other readers, sending reading history on first sign-in, and plugin updates."),
                sub_item_table = self:settingsMenu(),
            })
            return items
        end,
    }
end

return Shisho
