local spacing_ms = 470
local thread_id = 0

function setup(thread)
    thread_id = thread_id + 1
    thread:set("seed", thread_id)
end

function init(args)
    if args[1] then
        spacing_ms = tonumber(args[1])
        assert(spacing_ms and spacing_ms >= 30 and spacing_ms == math.floor(spacing_ms),
               "expected an integer delay of at least 30 ms")
    end
    math.randomseed(seed)
end

function delay()
    -- Jitter spreads writes across the open connections.
    return spacing_ms + math.random(-25, 25)
end

function done(summary)
    local e = summary.errors
    local socket_errors = e.connect + e.read + e.write + e.timeout
    print(string.format("HTTP errors (4xx/5xx): %d", e.status))
    print(string.format("Socket errors (total): %d", socket_errors))
end
