-- Drives a real KOReader headless, the way KOReader's own unit tests start it
-- (spec/unit/commonrequire.lua): a dummy framebuffer, dummy input, and a
-- ReaderUI with its plugins loaded. Each run does one command and prints one
-- JSON object. Reading state lasts between runs in KOReader's own settings
-- and sidecars under $HOME.
--
-- Run from KOReader's directory: ./luajit driver.lua '{"command": "open", ...}'

io.stdout:setvbuf("no")
local real_stdout = io.stdout

require("setupkoenv")

local DataStorage = require("datastorage")
local lfs = require("libs/libkoreader-lfs")
lfs.mkdir(DataStorage:getDataDir() .. "/settings")
lfs.mkdir(DataStorage:getDataDir() .. "/docsettings")

require("dbg"):turnOff()
local logger = require("logger")
logger:setLevel(logger.levels.err)

G_defaults = require("luadefaults"):open(DataStorage:getDataDir() .. "/defaults.custom.lua")
G_reader_settings = require("luasettings"):open(DataStorage:getDataDir() .. "/settings.reader.lua")
if not G_reader_settings:has("device_id") then
    G_reader_settings:saveSetting("device_id", require("frontend/random").uuid())
end
-- Sidecars beside the books would land in read-only mounts and the books
-- directory, so they go in KOReader's data directory.
G_reader_settings:saveSetting("document_metadata_folder", "dir")
-- The books directory is KOReader's home folder, as an e-reader's is.
G_reader_settings:saveSetting("home_dir", "/books")

einkfb = require("ffi/framebuffer") --luacheck: ignore
einkfb.dummy = true --luacheck: ignore

local Device = require("device")
local Screen = Device.screen
Screen:init()
require("document/canvascontext"):init(Device)
Device.input.dummy = true

local JSON = require("json")
local args = JSON.decode(arg[1])

-- KOReader's home folder, and the folder its OPDS catalogs download to, when
-- a command moves them, set before KOReader starts.
if args.home_dir then G_reader_settings:saveSetting("home_dir", args.home_dir) end
if args.download_dir then G_reader_settings:saveSetting("download_dir", args.download_dir) end

local function respond(result)
    real_stdout:write("\n@@RESULT@@", JSON.encode(result), "\n")
    real_stdout:flush()
end

local function fail(message)
    respond({ ok = false, error = tostring(message) })
    os.exit(1, true)
end

-- Records what KOReader shows, as a person on the device would read it.
local UIManager = require("ui/uimanager")
local shown = {}
local confirm_box
-- shown_under_sleep_screen says a question was shown while the sleep screen
-- was still up, hidden behind it.
local shown_under_sleep_screen = false
-- net is the faked Wi-Fi, once a command fakes it (stubNetwork).
local net
local real_show = UIManager.show
UIManager.show = function(ui, widget, ...)
    if widget and widget.text then
        table.insert(shown, widget.text)
    end
    if widget and widget.ok_callback then
        confirm_box = widget
        if require("device").screen_saver_mode then shown_under_sleep_screen = true end
    end
    return real_show(ui, widget, ...)
end

-- STEP_AHEAD is how far ahead stepUI runs scheduled work: past the short
-- delays KOReader and the plugin wait before acting, but short of daily
-- sync's timer, which a scenario sets well away from now. KOReader counts
-- task times in microseconds, so it goes through time.s.
local STEP_AHEAD = require("ui/time").s(60)

-- Runs what KOReader has scheduled within STEP_AHEAD and repaints, as its
-- event loop would. Timeouts shift back so that work runs now, and
-- dismissing is left to the caller, so a pop-up is still on screen for a
-- screenshot.
local function stepUI()
    UIManager:shiftScheduledTasksBy(-STEP_AHEAD)
    UIManager:setInputTimeout(0)
    pcall(function() UIManager:handleInput() end)
    UIManager:forceRePaint()
end

-- stepSeconds runs KOReader's event loop for seconds, a second at a time, so
-- a timer a minute or two out comes due at its own time rather than with the
-- first step, as it does in stepUI.
local function stepSeconds(seconds)
    local one = require("ui/time").s(1)
    for __ = 1, seconds do
        UIManager:shiftScheduledTasksBy(-one)
        UIManager:setInputTimeout(0)
        pcall(function() UIManager:handleInput() end)
    end
    UIManager:forceRePaint()
end

-- turnPages turns args.turns pages, as a reader does.
local function turnPages(ui)
    local Event = require("ui/event")
    for __ = 1, args.turns or 0 do ui:handleEvent(Event:new("GotoViewRel", 1)) end
end

-- stubBusyNetwork has something other than the plugin send over Wi-Fi all
-- the while, as a download does, in the count KOReader keeps of packets
-- sent.
local function stubBusyNetwork()
    local sent = 0
    require("ui/network/networklistener")._getTxPackets = function()
        sent = sent + 1000
        return sent
    end
end

local function screenshot(path)
    if not path then return end
    stepUI()
    Screen:shot(path)
end

-- openReader opens args.file in KOReader's reader, then runs step, stepUI
-- unless given, and returns the reader.
local function openReader(step)
    if not args.file then fail("--file is required") end
    if lfs.attributes(args.file, "mode") ~= "file" then fail("no such file: " .. args.file) end
    local DocumentRegistry = require("document/documentregistry")
    local ReaderUI = require("apps/reader/readerui")
    local provider = DocumentRegistry:getProvider(args.file)
    local document = DocumentRegistry:openDocument(args.file, provider)
    if not document then fail("KOReader could not open " .. args.file) end
    local ui = ReaderUI:new{ dimen = Screen:getSize(), document = document }
    UIManager:show(ui)
    ;(step or stepUI)()
    return ui
end

local function withReader(fn)
    local ui = openReader()
    -- "page" or "scroll", KOReader's page and continuous views. Each run
    -- starts in the default, so a command that reads the position names the
    -- view it was read in.
    if args.view and ui.rolling then
        local Event = require("ui/event")
        ui:handleEvent(Event:new("SetViewMode", args.view))
        stepUI()
    end
    -- KOReader skips a pull or a queued push within 25 seconds of its last,
    -- timed from when the machine booted and starting from 0. So for the
    -- first 25 seconds after a boot it skips them all, silently, and Docker
    -- Desktop boots its VM afresh after it idles. Each command is a new
    -- KOReader that has never synced, so nothing is recent.
    if ui.kosync then
        ui.kosync.pull_timestamp = -math.huge
        ui.kosync.push_timestamp = -math.huge
    end
    local out = fn(ui, ui.kosync) or {}
    return ui, out
end

local function state(ui)
    local kosync = ui.kosync
    local pages = ui.document.info.has_pages
    local page_count = ui.document:getPageCount()
    return {
        hash = kosync:getDocumentDigest(),
        progress = tostring(kosync:getLastProgress()),
        percentage = kosync:getLastPercent(),
        page = ui:getCurrentPage(),
        page_count = page_count,
        page_based = pages and true or false,
    }
end

local function finish(ui, out)
    out.ok = true
    for k, v in pairs(state(ui)) do
        if out[k] == nil then out[k] = v end
    end
    screenshot(args.screenshot)
    out.shown = shown
    ui:saveSettings()
    if ui.kosync then ui.kosync:onFlushSettings() end
    G_reader_settings:flush()
    respond(out)
    os.exit(0, true)
end

local function runWithReader(fn)
    local ui, out = withReader(fn)
    finish(ui, out)
end

local function gotoCommand(ui)
    local Event = require("ui/event")
    if args.xpointer then
        ui:handleEvent(Event:new("GotoXPointer", args.xpointer))
    elseif args.page then
        ui:handleEvent(Event:new("GotoPage", args.page))
    elseif args.percent and args.view == "scroll" and ui.rolling then
        -- Continuous view has no pages to count; this is its own go-to-percent.
        ui:handleEvent(Event:new("GotoPercent", args.percent))
    elseif args.percent then
        -- Page 1 is 0%, and the last page is 100%, as KOReader's skim dialog
        -- and its reported percentage have it.
        local count = ui.document:getPageCount()
        local page = math.max(1, math.min(count, math.floor(count * args.percent / 100 + 0.5)))
        ui:handleEvent(Event:new("GotoPage", page))
    else
        fail("goto needs --page, --percent, or --xpointer")
    end
    stepUI()
    -- A page turn is what makes KOReader note the time it compares a pull to.
    if ui.kosync then ui.kosync.last_page_turn_timestamp = os.time() end
end

local commands = {}

commands.digest = function()
    if not args.file then fail("--file is required") end
    respond({ ok = true, hash = require("util").partialMD5(args.file) })
    os.exit(0, true)
end

commands.download = function()
    local http = require("socket.http")
    local ltn12 = require("ltn12")
    local mime = require("mime")
    local socketutil = require("socketutil")
    local output = assert(io.open(args.output, "wb"))
    local headers = {}
    if args.username then
        headers["Authorization"] = "Basic " .. mime.b64(args.username .. ":" .. (args.password or ""))
    end
    socketutil:set_timeout(60, 300)
    local _, status = http.request{
        url = args.url,
        headers = headers,
        sink = ltn12.sink.file(output),
    }
    socketutil:reset_timeout()
    if status ~= 200 then
        os.remove(args.output)
        fail("download returned " .. tostring(status))
    end
    respond({ ok = true, path = args.output, hash = require("util").partialMD5(args.output) })
    os.exit(0, true)
end

commands.open = function()
    runWithReader(function() end)
end

commands["goto"] = function()
    runWithReader(function(ui) gotoCommand(ui) end)
end

commands.screenshot = commands.open

-- Every word start in a reflowable book, as crengine writes its XPointer, with
-- the text from there to the next one: what tests of XPointer translation
-- expect, taken from KOReader rather than written by hand.
commands.xpointers = function()
    runWithReader(function(ui)
        local document = ui.document
        if document.info.has_pages then fail("xpointers needs a reflowable book") end
        local words = {}
        local xp = document:getNextVisibleWordStart("/body/DocFragment[1]")
        -- The first word may be where the document starts.
        local first = document:getPrevVisibleWordStart(xp)
        if first and document:compareXPointers(first, xp) == 1 then xp = first end
        while xp and #words < 5000 do
            local next_xp = document:getNextVisibleWordStart(xp)
            if not next_xp or document:compareXPointers(xp, next_xp) ~= 1 then
                table.insert(words, { xpointer = xp })
                break
            end
            table.insert(words, { xpointer = xp, text = document:getTextFromXPointers(xp, next_xp) })
            xp = next_xp
        end
        return { words = words }
    end)
end

-- The top of every page of a reflowable book, as KOReader syncs its place
-- there: what tests of XPointer translation expect for a page that starts
-- with an image, which no word start names.
commands.pages = function()
    runWithReader(function(ui, kosync)
        if ui.document.info.has_pages then fail("pages needs a reflowable book") end
        local Event = require("ui/event")
        local pages = {}
        for page = 1, ui.document:getPageCount() do
            ui:handleEvent(Event:new("GotoPage", page))
            stepUI()
            table.insert(pages, { page = page, xpointer = tostring(kosync:getLastProgress()) })
        end
        return { pages = pages }
    end)
end

local function accountCommand(call)
    if not args.file then fail("--file is required") end
    runWithReader(function(_, kosync)
        kosync.settings.custom_server = args.server or kosync.settings.custom_server
        call(kosync)
        kosync.updated = true
        return { logged_in = kosync.settings.userkey ~= nil and kosync.settings.username == args.username }
    end)
end

commands.login = function()
    accountCommand(function(kosync)
        kosync.settings.username = nil
        kosync.settings.userkey = nil
        kosync:doLogin(args.username, args.password)
    end)
end

commands.register = function()
    accountCommand(function(kosync)
        kosync.settings.username = nil
        kosync.settings.userkey = nil
        kosync:doRegister(args.username, args.password)
    end)
end

commands.push = function()
    runWithReader(function(_, kosync)
        kosync:updateProgress(false, true)
    end)
end

commands.pull = function()
    local mode = args.mode or "silent"
    -- What the server answered, if KOReader asked, so a pull that does
    -- nothing says why: no request at all, a failed one, or an answer
    -- KOReader chose to ignore.
    local received
    runWithReader(function(ui, kosync)
        -- The plugin's modules load with the reader.
        local KOSyncClient = require("KOSyncClient")
        local get_progress = KOSyncClient.get_progress
        KOSyncClient.get_progress = function(client, username, userkey, document, callback)
            return get_progress(client, username, userkey, document, function(ok, body)
                received = { ok = ok, body = body }
                callback(ok, body)
            end)
        end
        -- 1 is prompt and 2 is silent, the plugin's SYNC_STRATEGY.
        kosync.settings.sync_forward = mode == "prompt" and 1 or 2
        kosync.settings.sync_backward = mode == "prompt" and 1 or 2
        -- Interactive is the menu's Pull progress; otherwise it's the pull an
        -- open or a wake does, which is the path that prompts.
        kosync:getProgress(false, mode == "interactive")
        stepUI()
        local out = { prompted = confirm_box and confirm_box.text or nil, received = received or false }
        if confirm_box and args.confirm then
            confirm_box.ok_callback()
            stepUI()
        end
        return out
    end)
end

commands["queue-push"] = function()
    runWithReader(function(_, kosync)
        local server = kosync.settings.custom_server
        -- Nothing listens on this port, as with a device out of Wi-Fi range.
        kosync.settings.custom_server = "http://127.0.0.1:1"
        kosync:updateProgress(false, false)
        kosync.settings.custom_server = server
        kosync.push_timestamp = 0
        return { queued = require("KOSyncQueue"):count() }
    end)
end

commands.drain = function()
    runWithReader(function(_, kosync)
        local queue = require("KOSyncQueue")
        local before = queue:count()
        kosync:drainQueue()
        return { drained = before - queue:count(), queued = queue:count() }
    end)
end

-- The KOReader plugin ---------------------------------------------------------

-- How often the plugin told the file browser to redraw, by announcing that
-- books' metadata changed.
local redrawn = 0

-- What the plugin and KOReader's OPDS catalog list hold, read back from
-- their files as a person inspecting the device would.
local function pluginReport(plugin, extra)
    local LuaSettings = require("luasettings")
    local report = extra or {}
    report.redrawn = redrawn
    if net then
        report.wifi_turned_on = net.turned_on
        report.wifi_left_on = net.radio
        report.turn_offs = net.turn_offs
        report.reconnects = net.reconnects
        report.wifi_was_on = G_reader_settings:isTrue("wifi_was_on")
        report.syncs = net.syncs
        report.synced_offline = net.synced_offline or false
        report.wifi_script_running = net.scriptRunning()
        report.wifi_scripts_overlapped = net.overlapped or false
    end
    report.shown_under_sleep_screen = shown_under_sleep_screen
    local Dispatcher = require("dispatcher")
    local title = Dispatcher:getNameFromItem("shisho_sync_now")
    if title ~= "Unknown item" then report.gesture_title = title end
    local state = LuaSettings:open(DataStorage:getSettingsDir() .. "/shisho.lua").data
    report.servers = state.servers or {}
    report.journal = type(state.journal) == "table" and type(state.journal.entries) == "table"
        and #state.journal.entries or 0
    report.installed_from = state.installed_from
    report.pairing_handled = state.pairing_handled
    if plugin then
        -- Read from disk, so an install shows the plugin KOReader loads next.
        local stamps = dofile(plugin.path .. "/shisho/stamps.lua").load(plugin.path)
        report.version = stamps.version
        report.hash = stamps.hash
        report.offer = plugin.offer
        if plugin.sign_in_dialog then
            report.sign_in_url = plugin.sign_in_dialog.shisho_prefilled_url or ""
        end
    end
    -- Each book's status and Rating, as its sidecar holds them.
    local DocSettings = require("docsettings")
    local sidecars = {}
    for name in lfs.dir("/books") do
        local path = "/books/" .. name
        if lfs.attributes(path, "mode") == "file" and DocSettings:hasSidecarFile(path) then
            local summary = DocSettings:open(path):readSetting("summary")
            sidecars[name] = summary and { status = summary.status, rating = summary.rating, modified = summary.modified } or {}
        end
    end
    report.sidecars = next(sidecars) and sidecars or nil
    -- Before v2025.04, KOReader kept the list in its own settings.
    if args.legacy_opds then return report, G_reader_settings:readSetting("opds_servers") or {} end
    local opds = LuaSettings:open(DataStorage:getSettingsDir() .. "/opds.lua").data
    return report, opds.servers or {}
end

-- pluginSettings are the plugin's settings from args: wifi_sync, when it
-- turns Wi-Fi on to sync, and newer, what a newer place from another reader
-- does.
local function pluginSettings()
    return { wifi_sync = args.wifi_sync, newer = args.newer }
end

-- seedPluginSettings saves values among the plugin's settings before
-- KOReader starts, as a person set them earlier.
local function seedPluginSettings(values)
    if next(values) == nil then return end
    local LuaSettings = require("luasettings")
    local file = LuaSettings:open(DataStorage:getSettingsDir() .. "/shisho.lua")
    local settings = file:readSetting("settings") or {}
    for key, value in pairs(values) do settings[key] = value end
    file:saveSetting("settings", settings)
    file:flush()
end

-- countSyncs counts the syncs plugin runs from now on in the report, and
-- whether one started before Wi-Fi reached the internet.
local function countSyncs(plugin)
    local syncServers = plugin.syncServers
    plugin.syncServers = function(...)
        net.syncs = net.syncs + 1
        -- A sync that starts before Wi-Fi reaches the internet fails to
        -- reach the server.
        if not net.online then net.synced_offline = true end
        return syncServers(...)
    end
end

-- stubNetwork fakes a Kobo's Wi-Fi under KOReader's own network manager.
-- net.radio is whether Wi-Fi is on, net.connected whether it has an address
-- on a network, and net.online whether it reaches the internet, which the
-- caller can change. Only the device's
-- own parts are faked: KOReader's background reconnect (restoreWifiAsync)
-- and its direct turn-on (turnOnWifi, which on a Kobo shows "Connected to
-- network" as it connects) turn Wi-Fi on and connect at once, and
-- KOReader's connectivity check, beforeWifiAction, goOnlineToRun, and the
-- rest run as KOReader's code. KOReader's Linux build has no background
-- reconnect, so the device says it has one, as a Kobo does.
--
-- From args: turn_on sets KOReader's Turn on, which otherwise asks, its
-- default; wifi_fails makes every connection fail, and reconnect_fails only
-- the background reconnect; no_wifi_restore and not_seamless make the device
-- one without the background reconnect, or one that needs the person to turn
-- Wi-Fi on, as Android does; missing removes network manager functions;
-- wifi_was_on sets KOReader's note that Wi-Fi was on; radio_on starts with
-- Wi-Fi on but connected to nothing; no_internet leaves the background
-- reconnect's network without a way to the internet; wifi_taken_by turns
-- Wi-Fi off a few seconds into the background reconnect (takeWifi).
--
-- Behind the sleep screen the plugin waits without KOReader's event loop
-- running, sleeping between looks, so there each sleep is what brings the
-- background reconnect along: online after a few, or, when it fails, Wi-Fi
-- off again after 15 seconds of them, as a Kobo's reconnect turns it off.
--
-- Loading NetworkMgr broadcasts NetworkConnected when the machine running
-- the container is online, so that's dropped until net.listening, and
-- commands deliver the event themselves until then.
local function stubNetwork(online)
    -- scripts are the background reconnects still running, which on a Kobo
    -- are a shell script each. One that finds no network in 17 seconds turns
    -- Wi-Fi off, under whatever connected since, unless it was stopped.
    local scripts, sleeps = {}, 0
    local function endScript(script)
        if not scripts[script] then return end
        scripts[script] = nil
        net.radio, net.connected, net.online = false, false, false
    end
    local function startScript()
        local script = {}
        scripts[script] = true
        sleeps = 0
        UIManager:scheduleIn(17, function() endScript(script) end)
        return script
    end
    -- The plugin and KOReader stop and look for the script with pkill. As in
    -- a Kobo's BusyBox, it finds a script by name only with -f.
    local execute = os.execute
    os.execute = function(command, ...)
        if type(command) ~= "string" or not command:find("pkill", 1, true) then return execute(command, ...) end
        if not command:find(" -f ", 1, true) then return 256 end
        if command:find("[a]ble-wifi.sh", 1, true) then
            net.switching = math.max(0, net.switching - 1)
            return net.switching > 0 and 0 or 256
        end
        local running = next(scripts) ~= nil
        if command:find("-TERM", 1, true) then scripts = {} end
        return running and 0 or 256
    end
    -- takeWifi has something else turn Wi-Fi off a few seconds into a
    -- background reconnect, as wifi_taken_by says, and reports whether it
    -- does so before it connects.
    local takes = 0
    local function takeWifi()
        local by = args.wifi_taken_by
        takes = takes + 1
        if not by or takes > ((by == "bluetooth_again" or by == "bluetooth_connected") and 2 or 1) then return false end
        local NetworkMgr = require("ui/network/manager")
        net.take = function()
            net.take = nil
            if by == "person" then return NetworkMgr:disableWifi(nil, true) end
            -- It ran a reconnect of its own, unless Wi-Fi was already on.
            if by == "bluetooth_unseen" or by == "bluetooth_address" then scripts = {} else startScript() end
            NetworkMgr:turnOffWifi()
            if by == "bluetooth_person_off" then
                UIManager:scheduleIn(3, function() NetworkMgr:disableWifi(nil, true) end)
            elseif by == "bluetooth_person_on" then
                UIManager:scheduleIn(3, function() NetworkMgr:turnOnWifiAndWaitForConnection() end)
            end
        end
        if by == "bluetooth_address" then UIManager:scheduleIn(3, function() net.connected = true end) end
        local connects = by == "bluetooth_connected" and takes == 2
        UIManager:scheduleIn(connects and 1 or 4, function() if net.take then net.take() end end)
        return not connects
    end
    net = {
        online = online and true or false,
        radio = (online or args.radio_on) and true or false,
        turned_on = false, turn_offs = 0, reconnects = 0, syncs = 0, listening = false,
        switching = args.radio_switching or 0,
    }
    function net.scriptRunning() return next(scripts) ~= nil end
    if args.reconnect_known then
        local file = require("luasettings"):open(DataStorage:getSettingsDir() .. "/shisho.lua")
        file:saveSetting("reconnect_connected", true)
        file:flush()
    end
    local broadcast = UIManager.broadcastEvent
    UIManager.broadcastEvent = function(ui, event)
        if event and event.handler == "onNetworkConnected" and not net.listening then return end
        if event and event.handler == "onBookMetadataChanged" then redrawn = redrawn + 1 end
        return broadcast(ui, event)
    end
    local Device = require("device")
    Device.hasWifiToggle = function() return true end
    Device.hasWifiRestore = function() return not args.no_wifi_restore end
    Device.hasSeamlessWifiToggle = function() return not args.not_seamless end
    local NetworkMgr = require("ui/network/manager")
    local InfoMessage = require("ui/widget/infomessage")
    require("ffi/util").usleep = function()
        sleeps = sleeps + 1
        if net.connected and not args.no_internet and sleeps >= 4 then net.online = true end
        if sleeps >= 60 then
            for script in pairs(scripts) do endScript(script) end
        end
        if net.take and sleeps >= 16 then net.take() end
    end
    NetworkMgr.isOnline = function() return net.online end
    NetworkMgr.isConnected = function() return net.connected or net.online end
    NetworkMgr.isWifiOn = function() return net.radio end
    NetworkMgr.hasLeaseForCurrentNetwork = function() return true end
    NetworkMgr.getCurrentNetwork = function()
        return (net.connected or net.online) and { ssid = "Harness" } or nil
    end
    NetworkMgr.restoreWifiAsync = function()
        net.reconnects = net.reconnects + 1
        if not net.radio then net.turned_on = true end
        net.radio = true
        if net.switching > 0 or next(scripts) then net.overlapped = true end
        local script = startScript()
        if args.wifi_fails or args.reconnect_fails or takeWifi() then return end
        -- A Kobo's background reconnect gets an address a moment before
        -- Wi-Fi reaches the internet, which KOReader's connectivity check
        -- doesn't wait for: here two of stepUI's steps later, after
        -- KOReader announced the connection and the plugin heard it. With
        -- no_internet, it never does.
        net.connected = true
        scripts[script] = nil
        if args.no_internet then return end
        UIManager:scheduleIn(1, function()
            UIManager:scheduleIn(1, function()
                if net.connected then net.online = true end
            end)
        end)
    end
    NetworkMgr.turnOnWifi = function(_, complete_callback)
        if not net.radio then net.turned_on = true end
        net.radio = true
        if args.wifi_fails then
            UIManager:show(InfoMessage:new{ text = "Connection failed", timeout = 3 })
            return false
        end
        net.online = true
        if complete_callback then complete_callback() end
        UIManager:show(InfoMessage:new{ text = "Connected to network Harness", timeout = 3 })
        return true
    end
    NetworkMgr.turnOffWifi = function(_, complete_callback)
        if net.radio then net.turn_offs = net.turn_offs + 1 end
        net.radio = false
        net.connected = false
        net.online = false
        if complete_callback then complete_callback() end
    end
    NetworkMgr.pending_connection = false
    NetworkMgr.pending_connectivity_check = false
    if args.turn_on then
        G_reader_settings:saveSetting("wifi_enable_action", "turn_on")
    else
        G_reader_settings:delSetting("wifi_enable_action")
    end
    if args.wifi_was_on then
        G_reader_settings:makeTrue("wifi_was_on")
    else
        G_reader_settings:makeFalse("wifi_was_on")
    end
    NetworkMgr.wifi_was_on = args.wifi_was_on and true or false
    for __, name in ipairs(args.missing or {}) do NetworkMgr[name] = nil end
    -- startKOReaderReconnect starts KOReader's own reconnect at wake, as
    -- Restore Wi-Fi connection on resume does, connecting a few seconds on.
    function net.startKOReaderReconnect()
        NetworkMgr:scheduleConnectivityCheck()
        net.radio = true
        local script = startScript()
        if args.reconnect_fails or takeWifi() then return end
        UIManager:scheduleIn(5, function()
            if not scripts[script] then return end
            scripts[script] = nil
            net.online = true
        end)
    end
    return net
end

-- settle runs what KOReader has scheduled a few times over, as its event
-- loop would while a connection comes up and a sync runs after it.
local function settle()
    for __ = 1, args.no_internet and 40 or 5 do stepUI() end
end

-- withPlugin starts KOReader's file manager with the plugin loaded, online
-- or not, runs fn, and reports. KOReader's restart is recorded, not done.
-- Wi-Fi's NetworkConnected reaches the plugin before fn, as at launch, or
-- with network_after, KOReader starts offline and Wi-Fi comes on just before
-- fn, which runs before the event arrives, as when a menu item turns Wi-Fi
-- on and runs its action before KOReader's event loop delivers the event.
-- While fn runs, KOReader's own announcements of a connection reach the
-- plugin, and the report counts the syncs.
local function withPlugin(fn, network_after)
    stubNetwork(args.online and not network_after)
    local online = net.online
    local restart = false
    UIManager.askForRestart = function() restart = true end
    UIManager.restartKOReader = function() restart = true end

    local FileManager = require("apps/filemanager/filemanager")
    FileManager:showFiles("/books")
    stepUI()
    local fm = FileManager.instance
    local plugin = fm and fm.shisho
    if not plugin then fail("the KOReader plugin didn't load") end
    -- Before v2026.07, KOReader's OPDS plugin read its list as it started and
    -- had no loadSettings.
    local old_opds = args.old_opds and fm.opds
    if old_opds then
        old_opds:loadSettings()
        old_opds.loadSettings = false
    end
    -- Before v2025.04, the list was KOReader's opds_servers setting, which
    -- the OPDS plugin read with its default catalogs as it loaded.
    if args.legacy_opds and fm.opds then
        fm.opds.loadSettings = false
        fm.opds.servers = false
        G_reader_settings:readSetting("opds_servers", {
            { title = "Project Gutenberg", url = "https://m.gutenberg.org/ebooks.opds/?format=opds" },
            { title = "Standard Ebooks", url = "https://standardebooks.org/feeds/opds" },
        })
    end
    if online and not network_after then
        plugin:onNetworkConnected()
        stepUI()
    end
    if args.online and network_after then
        online = true
        net.online = true
        net.radio = true
    end
    local checked_at = plugin.checked_at
    countSyncs(plugin)
    net.listening = not network_after
    local extra = fn and fn(plugin) or {}
    stepUI()
    if old_opds then
        old_opds.updated = true
        old_opds:onFlushSettings()
    end
    extra.checked_for_update = plugin.checked_at ~= checked_at
    if online and network_after then
        plugin:onNetworkConnected()
        stepUI()
    end
    screenshot(args.screenshot)
    extra.restart = restart
    extra.prompted = confirm_box and confirm_box.text or nil
    local report, opds = pluginReport(plugin, extra)
    G_reader_settings:flush()
    respond({ ok = true, plugin = report, opds = opds, shown = shown })
    os.exit(0, true)
end

commands["plugin-launch"] = function()
    withPlugin()
end

-- plugin-signin signs in, and with history answers whether to send reading
-- history, "send" or "skip", as a person tapping the question's button.
commands["plugin-signin"] = function()
    withPlugin(function(plugin)
        local ok, outcome, message
        if args.code then
            ok, outcome, message = plugin:signInWithCode(args.server, args.code)
        else
            ok, outcome, message = plugin:signInWithPassword(args.server, args.username, args.password)
        end
        local out = { signed_in = ok, outcome = outcome, message = message }
        if confirm_box and args.history then
            out.asked = confirm_box.text
            if args.history == "send" then confirm_box.ok_callback() else confirm_box.cancel_callback() end
            UIManager:close(confirm_box)
            stepUI()
        end
        return out
    end)
end

-- The Shisho menu under Tools, as KOReader's touch menu shows it, with what
-- each item reads.
commands["plugin-menu"] = function()
    withPlugin(function(plugin)
        local entries = {}
        plugin:addToMainMenu(entries)
        local items = entries.shisho.sub_item_table_func()
        -- toggle_enabled taps Enabled under the first server, as a person
        -- would, and the menu is then read as it is after.
        if args.toggle_enabled then
            for __, sub in ipairs(items[1] and items[1].sub_item_table or {}) do
                if sub.text == "Enabled" then sub.callback() end
            end
            stepUI()
            items = entries.shisho.sub_item_table_func()
        end
        -- send_history taps Send reading history under the first server, and
        -- send_history_again Send reading history again, and confirms, with
        -- Wi-Fi on, and the menu is then read as it is after.
        local send = args.send_history and "Send reading history"
            or args.send_history_again and "Send reading history again"
        if send then
            for __, sub in ipairs(items[1] and items[1].sub_item_table or {}) do
                if sub.text == send then sub.callback() end
            end
            if confirm_box then
                confirm_box.ok_callback()
                UIManager:close(confirm_box)
                confirm_box = nil
            end
            stepUI()
            items = entries.shisho.sub_item_table_func()
        end
        -- A submenu's items read "Parent > Item".
        local texts = {}
        -- Items with nothing to show when held, which KOReader shows as help.
        local without_help = {}
        local function note(text, item)
            table.insert(texts, text)
            if not (item.help_text or item.help_text_func) then
                table.insert(without_help, text)
            end
        end
        for __, item in ipairs(items) do
            local text = item.text_func and item.text_func() or item.text
            note(text, item)
            for __, sub in ipairs(item.sub_item_table or {}) do
                note(text .. " > " .. (sub.text_func and sub.text_func() or sub.text), sub)
            end
        end
        -- The file manager's own Tools tab, as KOReader sorts it.
        local tools = {}
        local menu = plugin.ui.menu
        menu:setUpdateItemTable()
        for __, tab in ipairs(menu.tab_item_table) do
            if tab.icon == "appbar.tools" then
                for __, item in ipairs(tab) do
                    table.insert(tools, item.text_func and item.text_func() or item.text or "----")
                end
            end
        end
        local TouchMenu = require("ui/widget/touchmenu")
        local touch_menu = TouchMenu:new{
            width = Screen:getWidth(),
            tab_item_table = { { text = entries.shisho.text, icon = "appbar.tools", table.unpack(items) } },
            show_parent = plugin.ui,
        }
        UIManager:show(touch_menu)
        -- open taps the top-level item with that text, as a person would, so
        -- the screenshot shows its submenu, back arrow and all.
        local opened
        if args.open then
            local target
            for __, item in ipairs(items) do
                if (item.text_func and item.text_func() or item.text) == args.open then target = item end
            end
            if not target then error("the Shisho menu has no item named " .. args.open) end
            -- Tapping an item without a submenu would run it, such as a sync.
            if not (target.sub_item_table or target.sub_item_table_func) then
                error("the Shisho menu's " .. args.open .. " has no submenu to open")
            end
            touch_menu:onMenuSelect(target)
            stepUI()
            opened = {}
            for __, item in ipairs(touch_menu.item_table) do
                table.insert(opened, item.text_func and item.text_func() or item.text)
            end
        end
        -- KOReader's JSON writes an empty table as an object, so none is nil.
        return { menu = texts, tools = tools, without_help = #without_help > 0 and without_help or nil, opened = opened }
    end)
end

commands["plugin-update"] = function()
    withPlugin(function(plugin)
        if args.from then
            local ok, message = plugin:installFrom(args.from)
            return { installed = ok, message = message }
        end
        -- Wi-Fi coming on already checked; this is the menu's check.
        confirm_box = nil
        plugin:checkForUpdate(true)
        stepUI()
        local out = { prompted_update = confirm_box and confirm_box.text or nil }
        if confirm_box and args.confirm then
            confirm_box.ok_callback()
            stepUI()
        end
        return out
    end, true)
end

-- seedStatistics adds rows to KOReader's statistics database, as reading
-- does: args.stats is a list of { document, page, total_pages, start_time,
-- duration }, each book's row found or made by its document hash. The
-- statistics plugin made the database when KOReader started.
local function seedStatistics()
    if type(args.stats) ~= "table" then return end
    local SQ3 = require("lua-ljsqlite3/init")
    local conn = SQ3.open(DataStorage:getSettingsDir() .. "/statistics.sqlite3")
    local books = {}
    local find = conn:prepare("SELECT id FROM book WHERE md5 = ?;")
    local add_book = conn:prepare("INSERT INTO book (title, authors, md5, pages, last_open) VALUES (?, 'Harness', ?, ?, ?);")
    local add_row = conn:prepare("INSERT OR IGNORE INTO page_stat_data VALUES (?, ?, ?, ?, ?);")
    for __, row in ipairs(args.stats) do
        local id = books[row.document]
        if not id then
            local found = find:reset():bind(row.document):step()
            if found then
                id = tonumber(found[1])
            else
                add_book:reset():bind("Book " .. row.document, row.document, row.total_pages, row.start_time):step()
                id = tonumber(conn:rowexec("SELECT last_insert_rowid();"))
            end
            books[row.document] = id
        end
        add_row:reset():bind(id, row.page, row.start_time, row.duration, row.total_pages):step()
    end
    conn:close()
end

-- resetStatistics resets the statistics of each book in
-- args.reset_documents, by document hash, as KOReader's Reset statistics for
-- the current book does: it deletes the book and its rows, and the book's
-- next rows go under a new book.
local function resetStatistics()
    if type(args.reset_documents) ~= "table" then return end
    local SQ3 = require("lua-ljsqlite3/init")
    local conn = SQ3.open(DataStorage:getSettingsDir() .. "/statistics.sqlite3")
    local find = conn:prepare("SELECT id FROM book WHERE md5 = ?;")
    local delete_book = conn:prepare("DELETE FROM book WHERE id = ?;")
    local delete_rows = conn:prepare("DELETE FROM page_stat_data WHERE id_book = ?;")
    for __, document in ipairs(args.reset_documents) do
        local found = find:reset():bind(document):step()
        if found then
            local id = tonumber(found[1])
            delete_book:reset():bind(id):step()
            delete_rows:reset():bind(id):step()
        end
    end
    conn:close()
end

-- seedSummaries writes books' sidecar statuses and stars: args.summaries is
-- { [file name] = { status, rating, modified } }, with the book's hash, as
-- KOReader records them when it opens a book and a person marks it.
local function seedSummaries()
    if type(args.summaries) ~= "table" then return end
    local DocSettings = require("docsettings")
    for name, summary in pairs(args.summaries) do
        local path = "/books/" .. name
        local doc_settings = DocSettings:open(path)
        doc_settings:saveSetting("partial_md5_checksum", require("util").partialMD5(path))
        doc_settings:saveSetting("summary", {
            status = summary.status ~= "" and summary.status or nil,
            rating = (tonumber(summary.rating) or 0) > 0 and summary.rating or nil,
            modified = summary.modified ~= "" and summary.modified or nil,
        })
        doc_settings:flush()
    end
end

-- plugin-sync seeds statistics, with Wi-Fi off, then turns Wi-Fi on, which
-- syncs by itself. With sync_now, it taps Sync now first instead.
commands["plugin-sync"] = function()
    -- Before the file browser starts, as KOReader saved them in an earlier
    -- session: its cover extraction then reads sidecars from a process of
    -- its own, and deletes one it catches half written.
    seedSummaries()
    withPlugin(function(plugin)
        if args.statistics_off then
            G_reader_settings:saveSetting("statistics", { is_enabled = false })
        end
        resetStatistics()
        seedStatistics()
        if args.sync_now then
            -- Sync now, as the menu runs it: only once Wi-Fi is on.
            local problems
            require("ui/network/manager"):runWhenOnline(function() problems = plugin:syncAll(true) end)
            -- An empty table encodes as an object, not a list.
            return { problems = problems and #problems > 0 and problems or nil }
        end
        return {}
    end, not args.sync_now)
end

-- sleepScreen is the text of the message left on top of the sleep screen, if
-- any, with the device going to sleep or woken behind it.
local function sleepScreen()
    local top = UIManager:getTopmostVisibleWidget()
    return top and top.text or nil
end

-- plugin-sleep seeds statistics with Wi-Fi off unless online, sets when the
-- plugin turns Wi-Fi on to sync to wifi_sync, or without it, turns on Sync on
-- sleep, the setting that choice replaced, as a plugin updated from before
-- has it, and puts the device to sleep: behind the sleep screen, as KOReader
-- shows it before plugins hear the device is going to sleep, or with awake,
-- without it.
commands["plugin-sleep"] = function()
    withPlugin(function(plugin)
        seedStatistics()
        if args.wifi_sync then
            plugin:saveSetting("wifi_sync", args.wifi_sync)
        else
            plugin:saveSetting("sync_on_sleep", true)
        end
        local Device = require("device")
        Device.screen_saver_mode = not args.awake
        plugin:onSuspend()
        -- KOReader's messages time out in a few seconds, and the device
        -- sleeps with what's there now.
        local left = not args.awake and sleepScreen() or nil
        settle()
        return { left_on_screen = left }
    end)
end

-- plugin-daily turns on daily sync, at daily_hour:daily_min when given, puts
-- the device to sleep, and reports the wake-up alarm the plugin set. With
-- fire, the alarm then goes off as a Kobo's does: the plugin's task runs,
-- KOReader removes it, and the device stays awake a while before sleeping
-- again. With awake, the device is awake when it goes off, as when the timer
-- runs daily sync.
commands["plugin-daily"] = function()
    withPlugin(function(plugin)
        seedStatistics()
        plugin:saveSettings{ daily_sync = true, daily_sync_hour = args.daily_hour, daily_sync_min = args.daily_min }
        -- The device's wake-up alarms, as KOReader's WakeupMgr keeps them.
        local Device = require("device")
        local tasks = {}
        Device.wakeup_mgr = {
            addTask = function(_, seconds, callback)
                table.insert(tasks, { epoch = os.time() + seconds, callback = callback })
                table.sort(tasks, function(a, b) return a.epoch < b.epoch end)
            end,
            removeTasks = function(_, epoch, callback)
                for i = #tasks, 1, -1 do
                    if (not epoch or tasks[i].epoch == epoch) and (not callback or tasks[i].callback == callback) then
                        table.remove(tasks, i)
                    end
                end
            end,
        }
        local function alarms()
            local out = {}
            for __, task in ipairs(tasks) do table.insert(out, task.epoch) end
            return #out > 0 and out or nil
        end
        -- KOReader shows the sleep screen before plugins hear the device is
        -- going to sleep, and an alarm wakes it behind that screen.
        Device.screen_saver_mode = true
        plugin:onSuspend()
        local armed = alarms()
        local left
        if args.fire and tasks[1] then
            Device.screen_saver_mode = not args.awake
            tasks[1].callback()
            table.remove(tasks, 1)
            -- Before KOReader's messages time out.
            left = not args.awake and sleepScreen() or nil
            settle()
        end
        return { alarms_armed = armed, alarms_after = alarms(), left_on_screen = left }
    end)
end

-- menuItem finds the item with text in a menu or its submenus.
local function menuItem(items, text)
    for __, item in ipairs(items) do
        if (item.text_func and item.text_func() or item.text) == text then return item end
        local found = item.sub_item_table and menuItem(item.sub_item_table, text)
        if found then return found end
    end
end

-- signInDialog fills in the plugin's sign-in dialog and taps Sign in, as a
-- person would.
local function signInDialog(dialog, values)
    for i, value in ipairs(values) do dialog.input_fields[i]:setText(value) end
    for __, row in ipairs(dialog.buttons) do
        for __, button in ipairs(row) do
            if button.text == "Sign in" then return button.callback() end
        end
    end
    error("the sign-in dialog has no Sign in button")
end

-- plugin-tap taps something that needs the network, with Wi-Fi off unless
-- online, after seeding statistics: args.tap in the Shisho menu, "Sign in"
-- with a code or "Sign in with password" in the sign-in dialog, or with
-- gesture, Sync now as KOReader's gesture action. With confirm, the question
-- the tap asks is answered yes, and with twice, it's tapped again at once.
-- With koreader_reconnecting, KOReader's own reconnect at wake is under way
-- as it's tapped, and with sleep, the device goes to sleep right after. KOReader then runs a while, as it would after the tap.
commands["plugin-tap"] = function()
    withPlugin(function(plugin)
        seedStatistics()
        if args.koreader_reconnecting then net.startKOReaderReconnect() end
        confirm_box = nil
        if args.gesture then
            require("dispatcher"):execute({ shisho_sync_now = true })
        elseif args.tap == "Sign in" then
            plugin:showSignIn(args.server)
            signInDialog(plugin.sign_in_dialog, { args.server, args.code })
        elseif args.tap == "Sign in with password" then
            plugin:showPasswordSignIn(args.server)
            signInDialog(plugin.sign_in_dialog, { args.server, args.username, args.password })
        else
            local entries = {}
            plugin:addToMainMenu(entries)
            local item = menuItem(entries.shisho.sub_item_table_func(), args.tap)
            if not item then error("the Shisho menu has no item named " .. tostring(args.tap)) end
            item.callback()
            -- Send reading history asks first.
            if args.confirm and confirm_box then
                local box = confirm_box
                confirm_box = nil
                UIManager:close(box)
                box.ok_callback()
            end
            -- A second tap, before Wi-Fi is up.
            if args.twice then item.callback() end
        end
        -- The device goes to sleep before Wi-Fi is up, KOReader turning Wi-Fi
        -- off first.
        if args.sleep then
            require("ui/network/manager"):disableWifi()
            require("device").screen_saver_mode = true
            plugin:onSuspend()
        end
        settle()
        return { signed_in = #plugin.state:servers() > 0 }
    end)
end

-- plugin-read opens a book with Wi-Fi on or off, turns pages one at a
-- time as a reader does, and then, with close or sleep, closes the book or
-- puts the device to sleep, as KOReader's events would.
commands["plugin-read"] = function()
    stubNetwork(args.online)
    runWithReader(function(ui)
        local plugin = ui.shisho
        if not plugin then fail("the KOReader plugin didn't load") end
        stepUI()
        local Event = require("ui/event")
        -- With pause, the reader stays that many seconds on each page, and
        -- KOReader's statistics, set to count a page read after that long,
        -- record the time. They hold it in memory until they write it.
        if args.pause and ui.statistics then ui.statistics.settings.min_sec = args.pause end
        for __ = 1, args.turns or 0 do
            if args.pause then require("ffi/util").sleep(args.pause) end
            ui:handleEvent(Event:new("GotoViewRel", 1))
            stepUI()
        end
        -- Mark as finished, as the end-of-book prompt does.
        if args.mark_finished then
            ui.status:markBook(true)
            stepUI()
        end
        -- Stars, as Book status sets them.
        if args.stars then
            local summary = ui.doc_settings:readSetting("summary", {})
            summary.rating = args.stars > 0 and args.stars or nil
        end
        if args.close then
            plugin:onCloseDocument()
            stepUI()
        end
        if args.sleep then
            plugin:onSuspend()
            stepUI()
        end
        -- KOReader saves the book's sidecar as it closes, so the report reads
        -- what it holds.
        ui:saveSettings()
        return { plugin = pluginReport(plugin) }
    end)
end

-- plugin-open opens a book in the reader with the plugin loaded, online or
-- not, with the plugin's settings from args (seedPluginSettings): opening
-- pulls its position. Then it can go to a place, and tap Sync now, or with
-- gesture, run it as KOReader's gesture action.
commands["plugin-open"] = function()
    seedPluginSettings(pluginSettings())
    stubNetwork(args.online)
    runWithReader(function(ui)
        local plugin = ui.shisho
        if not plugin then fail("the KOReader plugin didn't load") end
        stepUI()
        -- With wait, KOReader runs that many seconds, as while opening the
        -- book turns Wi-Fi on and checks for a newer place, after turning
        -- turns pages, before Wi-Fi is up.
        if args.wait then
            turnPages(ui)
            stepSeconds(args.wait)
        end
        local out = { prompted = confirm_box and confirm_box.text or nil }
        if confirm_box and args.confirm then
            confirm_box.ok_callback()
            stepUI()
        end
        if args.page or args.xpointer or args.percent then
            gotoCommand(ui)
            stepUI()
        end
        if args.sync_now then
            plugin:syncAll(true)
            stepUI()
        end
        -- Sync now as KOReader's gesture action, in the reader.
        if args.gesture then
            require("dispatcher"):execute({ shisho_sync_now = true })
            settle()
        end
        out.plugin = pluginReport(plugin)
        return out
    end)
end

-- wake wakes the device as KOReader's Resume event does, the device having
-- slept a while, so the last sync and the last pull of the open book's place
-- aren't recent, or with synced_ago and pulled_ago, ended that many seconds
-- ago. With slept_first, the device then goes to sleep just before, as
-- KOReader puts it to sleep, so the last sync is the sleep sync's. With
-- sleep_screen_for, the sleep screen stays up that many seconds after. With
-- koreader_restore, KOReader's Restore Wi-Fi connection on resume is on and
-- brings Wi-Fi back, hearing of the wake after the plugin, the order that
-- tests the plugin waiting for it.
local function wake(plugin)
    local Device = require("device")
    if not args.slept_first or args.synced_ago or args.pulled_ago then
        plugin.synced_at = args.synced_ago and os.time() - args.synced_ago or nil
        plugin.place_checked_at = args.pulled_ago and os.time() - args.pulled_ago or nil
    end
    if args.slept_first then
        require("ui/network/manager"):disableWifi()
        Device.screen_saver_mode = true
        plugin:onSuspend()
        stepUI()
    end
    Device.screen_saver_mode = false
    -- KOReader keeps the sleep screen up a while after the wake, as its
    -- Postpone screen update after wake-up does.
    if args.sleep_screen_for then
        Device.screen_saver_mode = true
        -- KOReader announces it as it closes the sleep screen, and notes
        -- it's gone just after.
        UIManager:scheduleIn(args.sleep_screen_for, function()
            UIManager:broadcastEvent(require("ui/event"):new("OutOfScreenSaver"))
            Device.screen_saver_mode = false
        end)
    end
    if args.koreader_restore then
        G_reader_settings:makeTrue("auto_restore_wifi")
        G_reader_settings:makeTrue("wifi_was_on")
        require("ui/network/manager").wifi_was_on = true
    end
    plugin:onResume()
    if args.koreader_restore then net.startKOReaderReconnect() end
end

-- answer answers the question left asking, if any, as a person would: with
-- confirm, Go; and reports it.
local function answer(out)
    out.prompted = confirm_box and confirm_box.text or nil
    if confirm_box and args.confirm then
        confirm_box.ok_callback()
        stepUI()
    end
end

-- goBack presses KOReader's Back, as its key or gesture does, reporting the
-- place it left.
local function goBack(ui, out)
    out.went_to = state(ui).progress
    ui:handleEvent(require("ui/event"):new("Back"))
    stepUI()
end

--[[--
plugin-wake wakes the device, with Wi-Fi off unless online, after setting the
plugin's settings from args (pluginSettings) once the book is open, so
opening it isn't what checks, and KOReader then runs for wait seconds, 30
unless given.

With file, it wakes with that book open, and with turns, pages are turned a
second in, once the check has begun and before Wi-Fi is up. With confirm, a
question is answered Go, and with back, KOReader's Back follows.

With from_browser, it wakes in the file browser instead, after seeding
statistics, and, with file, then opens that book open_after seconds on (wait
unless given), before the 2 minutes Wi-Fi is held for are up. With
window_ends, they run out, and wifi_on_before_window_end says whether Wi-Fi
was still on just before. With network_busy, something else uses Wi-Fi
meanwhile.
]]
commands["plugin-wake"] = function()
    local wait = args.wait or 30
    if args.file and not args.from_browser then
        -- Opened as the setting stood before, so opening it doesn't check.
        seedPluginSettings({ wifi_sync = "never" })
        stubNetwork(args.online)
        runWithReader(function(ui)
            local plugin = ui.shisho
            if not plugin then fail("the KOReader plugin didn't load") end
            stepUI()
            plugin:saveSettings(pluginSettings())
            countSyncs(plugin)
            net.listening = true
            local out = {}
            wake(plugin)
            if args.sleep_after then
                stepSeconds(args.sleep_after)
                -- As KOReader does: the sleep screen, then Wi-Fi off, then
                -- plugins hear of it.
                require("device").screen_saver_mode = true
                if net.radio then require("ui/network/manager"):disableWifi() end
                -- What's left of the wake's reconnect, which KOReader
                -- doesn't stop, turns the radio back on.
                if net.scriptRunning() then net.radio = true end
                plugin:onSuspend()
                out.plugin = pluginReport(plugin, { left_on_screen = sleepScreen() })
                return out
            end
            stepSeconds(1)
            turnPages(ui)
            stepSeconds(wait)
            answer(out)
            if args.back then goBack(ui, out) end
            out.plugin = pluginReport(plugin)
            return out
        end)
        return
    end
    withPlugin(function(plugin)
        seedStatistics()
        if args.network_busy then stubBusyNetwork() end
        plugin:saveSettings(pluginSettings())
        wake(plugin)
        local elapsed = args.open_after or wait
        stepSeconds(elapsed)
        local out = { wifi_on_after_wake = net.radio }
        if args.file then
            -- Opening a book closes the file browser, and its plugin, and the
            -- reader starts its own.
            require("apps/filemanager/filemanager").instance:onClose()
            local ui = openReader(function() end)
            countSyncs(ui.shisho)
            stepSeconds(wait)
            elapsed = elapsed + wait
            answer(out)
            out.wifi_on_after_open = net.radio
        end
        if args.window_ends then
            local window = require("shisho/sync").WAKE_WINDOW
            stepSeconds(math.max(0, window - 5 - elapsed))
            out.wifi_on_before_window_end = net.radio
            stepSeconds(15)
        end
        return out
    end)
end

local command = commands[args.command]
if not command then fail("unknown command: " .. tostring(args.command)) end
local ok, err = xpcall(command, debug.traceback)
if not ok then fail(err) end
