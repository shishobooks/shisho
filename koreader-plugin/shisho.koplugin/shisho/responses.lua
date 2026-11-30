-- What a server's answer means to the plugin. No UI.
local Protocol = require("shisho/protocol")
local _ = require("gettext")

local Responses = {}

--[[--
classify turns an HTTP status and Shisho's error body into what happened:
"ok", "needs_login" (the server no longer accepts this Device's sign-in),
"update_required" (it no longer accepts this plugin's protocol), "not_found",
"rate_limited", "demo", "unreachable" (no answer at all), or "error".
]]
function Responses.classify(code, body)
    local error_code = type(body) == "table" and type(body.error) == "table" and body.error.code or nil
    if code == 200 then return "ok" end
    if code == nil or type(code) ~= "number" then return "unreachable" end
    if code == 426 or error_code == "plugin_update_required" then return "update_required" end
    if code >= 300 and code < 400 then return "redirect" end
    if error_code == "demo_mode" then return "demo" end
    if code == 401 then return "needs_login" end
    if code == 404 then return "not_found" end
    if code == 429 then return "rate_limited" end
    return "error"
end

-- message is what to tell the user about an outcome, using the server's
-- own message where it sent one.
function Responses.message(outcome, body, info)
    local server_message = type(body) == "table" and type(body.error) == "table" and body.error.message or nil
    if outcome == "update_required" then
        if type(info) == "table" and type(info.protocol_max) == "number" and info.protocol_max < Protocol.version then
            return _("Update required: this plugin is newer than the server. Upgrade Shisho on it, or install the plugin it serves.")
        end
        return _("Update required: this server needs a newer KOReader plugin.")
    elseif outcome == "redirect" then
        return _("The server sent the plugin to another address. Enter the address the server is at, starting with https:// if it uses it.")
    elseif outcome == "unreachable" then
        return _("Couldn't reach the server. Check the URL and your network.")
    elseif outcome == "not_found" then
        return _("That pairing code is wrong or has expired. Press Pair on the Device's page in Shisho for a new one.")
    elseif outcome == "needs_login" then
        return server_message or _("Wrong username or Device password.")
    end
    return server_message or _("The server couldn't do that. Try again later.")
end

-- infoFromHeaders reads what a server that refused this plugin's protocol
-- said about itself, from the headers it sends a signed-in plugin.
function Responses.infoFromHeaders(headers)
    if type(headers) ~= "table" then return nil end
    local function header(name) return headers[name:lower()] end
    local info = {
        protocol_min = tonumber(header("X-Shisho-Protocol-Min")),
        protocol_max = tonumber(header("X-Shisho-Protocol-Max")),
        plugin_version = header("X-Shisho-Server-Plugin-Version"),
        plugin_hash = header("X-Shisho-Server-Plugin-Hash"),
        plugin_protocol = tonumber(header("X-Shisho-Server-Plugin-Protocol")),
    }
    if not (info.protocol_min and info.protocol_max and info.plugin_version and info.plugin_protocol) then
        return nil
    end
    return info
end

--[[--
note keeps what server says of itself current from any answer, so a server
upgraded or rolled back since its last check-in is noticed at once:

- server.info, what it serves, from a successful answer's body;
- server.capabilities, from the X-Shisho-Capabilities header every answer
  carries, errors included. Shisho's own answer without it, which has a JSON
  body, comes from a server from before capabilities, or rolled back to one,
  which lists none. No answer at all keeps what it last listed, and so does
  one that isn't Shisho's, such as a proxy's error page or a captive portal.
]]
function Responses.note(server, code, body, headers)
    if type(body) == "table" and type(body.server) == "table" then
        server.info = body.server
    end
    if type(code) ~= "number" or type(headers) ~= "table" then return end
    if headers["x-shisho-capabilities"] == nil and type(body) ~= "table" then return end
    local listed = {}
    for name in (headers["x-shisho-capabilities"] or ""):gmatch("[^,%s]+") do
        table.insert(listed, name)
    end
    server.capabilities = listed
end

--[[--
checkIn records a server's answer to a check-in on server: what it serves
when it answered, or refused this plugin's protocol, and whether it needs a
new sign-in or a newer plugin. An unreachable server keeps what it last
said. Returns the outcome.
]]
function Responses.checkIn(server, code, body, headers)
    local outcome = Responses.classify(code, body)
    -- A 200 that isn't the server's answer, as from a captive portal or a
    -- proxy, says nothing about the server. Its answer always describes it.
    if outcome == "ok" and not (type(body) == "table" and type(body.server) == "table") then
        outcome = "error"
    end
    Responses.note(server, code, body, headers)
    if outcome == "ok" then
        server.device_name = type(body) == "table" and body.device_name or server.device_name
        server.needs_login = nil
        server.update_required = nil
    elseif outcome == "needs_login" then
        server.needs_login = true
    elseif outcome == "update_required" then
        server.update_required = true
        server.needs_login = nil
        server.info = Responses.infoFromHeaders(headers) or server.info
    end
    return outcome
end

-- unchecked reports whether a check-in's outcome leaves what the server
-- offers unknown: it didn't answer, or didn't answer usably. A refused
-- sign-in or plugin has a status of its own.
function Responses.unchecked(outcome)
    return outcome ~= "ok" and outcome ~= "needs_login" and outcome ~= "update_required"
end

-- serverStatus is a short status for a signed-in server in the menu.
function Responses.serverStatus(server)
    if server.disabled then
        return _("Disabled")
    elseif server.update_required then
        return _("Update required")
    elseif server.needs_login then
        return _("Needs login")
    end
    return nil
end

return Responses
