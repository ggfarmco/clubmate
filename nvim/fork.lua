local here = ...
local F = {}

local stock_open = "Close the open Diffview tab, then open the review again."
local too_old = "Update 0xnorimori/diffview.nvim to open this review."

local review_keys = { "]a", "[a", "<leader>rc", "<leader>rl", "<leader>rr", "<leader>rx", "<leader>rd", "<leader>re" }

local function load_plugin()
  local ok, config = pcall(require, "lazy.core.config")
  if ok then
    if (config.plugins or {})["diffview.nvim"] then
      pcall(require("lazy").load, { plugins = { "diffview.nvim" } })
    end
  else
    pcall(vim.cmd.packadd, "diffview.nvim")
  end
end

local function configure()
  local actions = require("diffview.actions")
  local close = "<cmd>DiffviewClose<cr>"
  require("diffview").setup({
    enhanced_diff_hl = true,
    use_icons = false,
    signs = { fold_closed = " ", fold_open = " " },
    hooks = {
      diff_buf_read = function()
        vim.opt_local.wrap = false
        vim.opt_local.foldenable = false
      end,
      diff_buf_win_enter = function()
        vim.opt_local.foldenable = false
      end,
    },
    view = { default = { layout = "diff2_horizontal", winbar_info = true } },
    file_panel = {
      checkbox = { on = "󰄲", off = "󰄱" },
      listing_style = "tree",
      win_config = { position = "right", height = 15, win_opts = { signcolumn = "no" } },
    },
    file_history_panel = { win_config = { win_opts = { signcolumn = "no" } } },
    keymaps = {
      view = { q = close, e = actions.goto_file_edit },
      file_panel = { q = close, e = actions.goto_file_edit, s = actions.toggle_stage_entry, r = actions.toggle_reviewed_entry },
      file_history_panel = { q = close, e = actions.goto_file_edit },
    },
  })
  local own = {}
  for _, lhs in ipairs(review_keys) do
    for _, mode in ipairs({ "n", "x" }) do
      local map = vim.fn.maparg(lhs, mode, false, true)
      if map.lhs then
        own[#own + 1] = { mode, map }
      end
    end
  end
  require("nrev").setup()
  for _, m in ipairs(own) do
    vim.fn.mapset(m[1], false, m[2])
  end
end

-- A plugin manager can find its own diffview before the runtimepath, so the copy of the app has its own loader.
local function load_from(dir)
  table.insert(package.loaders, 2, function(name)
    if not (name:find("^diffview") or name:find("^nrev")) then
      return
    end
    local path = dir .. "/lua/" .. name:gsub("%.", "/")
    for _, file in ipairs({ path .. ".lua", path .. "/init.lua" }) do
      if vim.uv.fs_stat(file) then
        return assert(loadfile(file))
      end
    end
  end)
end

local function use_own_copy()
  local lib = package.loaded["diffview.lib"]
  if lib and #(lib.views or {}) > 0 then
    error(stock_open, 0)
  end
  for name in pairs(package.loaded) do
    if name == "diffview" or name:find("^diffview%.") then
      package.loaded[name] = nil
    end
  end
  _G.DiffviewGlobal = nil
  vim.g.diffview_nvim_loaded = nil
  local dir = here .. "/diffview.nvim"
  load_from(dir)
  vim.opt.rtp:prepend(dir)
  vim.cmd.source(vim.fn.fnameescape(dir .. "/plugin/diffview.lua"))
  configure()
  return require("diffview.clubmate")
end

-- An older fork runs a comment program of its own, which refuses the comment of a review of Clubmate after the user typed it.
local function check_comments()
  local ok, nrev = pcall(require, "nrev")
  local own = vim.g.clubmate_nrev
  if not ok or type(nrev) ~= "table" or type(nrev.bin) ~= "function" or (own and nrev.bin() ~= own) then
    error(too_old, 0)
  end
end

function F.review_api(need)
  local api = F.api(need)
  check_comments()
  return api
end

function F.api(need)
  load_plugin()
  local own = #vim.api.nvim_get_runtime_file("lua/diffview/clubmate.lua", false) > 0
  local api = own and require("diffview.clubmate") or use_own_copy()
  if (api.version or 0) < need then
    error(too_old, 0)
  end
  return api
end

return F
