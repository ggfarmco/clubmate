if vim.fn.has("nvim-0.10") == 0 or package.loaded["clubmate.client"] or vim.g.clubmate_started then
  return
end
vim.g.clubmate_started = true

local here = vim.fs.dirname(vim.fs.normalize(debug.getinfo(1, "S").source:sub(2)))
local tool = vim.fs.dirname(here) .. "/tools/clubmate"
local launched = vim.g.clubmate_launched == 1
local session = "clubmate-session"
local shells = { zsh = true, bash = true, fish = true, sh = true, dash = true, ksh = true, tcsh = true, nu = true, elvish = true }

local function parent(proc)
  local found = proc and proc.ppid > 1 and vim.api.nvim_get_proc(proc.ppid)
  return type(found) == "table" and found or nil
end

local function typed_by_hand()
  local proc = vim.api.nvim_get_proc(vim.uv.os_getpid())
  while type(proc) == "table" and proc.name == "nvim" do
    proc = parent(proc)
  end
  local above = type(proc) == "table" and shells[proc.name] and parent(proc)
  return above and above.name == session
end

if launched then
  -- The terminal gets its size after the start, and a message that waits for a key is not drawn again after that.
  local columns, lines = vim.o.columns, vim.o.lines
  vim.wait(500, function() return vim.o.columns ~= columns or vim.o.lines ~= lines end, 10)
  vim.cmd([[autocmd VimLeave * lua if #vim.api.nvim_list_uis() == 0 then vim.api.nvim_input("<CR>") end]])
elseif vim.env.TMUX or not typed_by_hand() then
  return
end
if not vim.uv.fs_stat(tool) then
  return
end

local cwd = vim.fn.getcwd()
local root = vim.fs.root(cwd, ".git") or cwd

local function start()
  if #vim.api.nvim_list_uis() == 0 then
    return
  end
  local load, err = loadfile(here .. "/client.lua")
  if not load then
    return vim.notify("Clubmate: " .. err, vim.log.levels.ERROR)
  end
  load(tool, root, here)
end

if vim.v.vim_did_enter == 1 then
  start()
else
  vim.api.nvim_create_autocmd("VimEnter", { once = true, callback = start })
end
