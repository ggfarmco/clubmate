local M = {}

local held

local IGNORED = { "ScrollWheel", "MouseMove", "^<Event>", "^<Cmd>", "^<Ignore>" }
local MOUSE = { "Mouse>$", "Drag>$", "Release>$" }

local function matches(name, patterns)
  for _, pattern in ipairs(patterns) do
    if name:find(pattern) then
      return true
    end
  end
  return false
end

local function hold()
  held = { global = vim.go.scrolloff, wins = {} }
  vim.go.scrolloff = 0
  for _, win in ipairs(vim.api.nvim_list_wins()) do
    local so = vim.api.nvim_get_option_value("scrolloff", { scope = "local", win = win })
    if so > 0 then
      held.wins[win] = so
      vim.api.nvim_set_option_value("scrolloff", 0, { scope = "local", win = win })
    end
  end
end

local function release()
  vim.go.scrolloff = held.global
  for win, so in pairs(held.wins) do
    if vim.api.nvim_win_is_valid(win) then
      vim.api.nvim_set_option_value("scrolloff", so, { scope = "local", win = win })
    end
  end
  held = nil
  if vim.fn.exists("#ScrollEOF#VimResized") == 1 then
    vim.api.nvim_exec_autocmds("VimResized", { group = "ScrollEOF" })
  end
end

function M.held()
  return held ~= nil
end

function M.setup()
  vim.on_key(function(_, typed)
    if not typed or typed == "" then
      return
    end
    local name = vim.fn.keytrans(typed)
    if matches(name, IGNORED) then
      return
    end
    if matches(name, MOUSE) then
      if not held then
        hold()
      end
    elseif held then
      release()
    end
  end, vim.api.nvim_create_namespace("clubmate.mouse"))
end

return M
