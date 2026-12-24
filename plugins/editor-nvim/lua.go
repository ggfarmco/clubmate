package main

const (
	offerLua       = "local ok, m = pcall(require, 'clubmate.import') if ok then m.offer() end"
	importErrorLua = "vim.notify(..., vim.log.levels.ERROR)"
	themeLua       = "local ok, m = pcall(require, 'clubmate.theme') if ok then m.apply(...) end"
)

const hookLua = `local chan = ...
local g = vim.api.nvim_create_augroup("clubmate", { clear = true })
local function emit(ev)
  local buf = vim.api.nvim_get_current_buf()
  local file = vim.bo[buf].buftype == "" and vim.api.nvim_buf_get_name(buf) or ""
  local lsp = {}
  for _, c in ipairs(vim.lsp.get_clients({ bufnr = buf })) do lsp[#lsp + 1] = c.name end
  pcall(vim.rpcnotify, chan, "clubmate", { event = ev, file = file, mode = vim.api.nvim_get_mode().mode, lsp = lsp, light = vim.b[buf].clubmate_light == true, statusline = vim.o.laststatus ~= 0 })
end
for _, ev in ipairs({ "BufEnter", "TabEnter", "ModeChanged", "LspAttach", "LspDetach", "DirChanged" }) do
  vim.api.nvim_create_autocmd(ev, { group = g, callback = function() vim.schedule(function() emit(ev) end) end })
end
vim.api.nvim_create_autocmd("OptionSet", { group = g, pattern = "laststatus", callback = function() vim.schedule(function() emit("OptionSet") end) end })
vim.api.nvim_create_autocmd("User", { group = g, pattern = "ClubmateOpenFailed", callback = function(ev)
  pcall(vim.rpcnotify, chan, "clubmate", { event = "open_error", message = ev.data.message })
end })
emit("BufEnter")
local m = type(package.loaded["clubmate"]) == "table" and package.loaded["clubmate"] or {}
package.loaded["clubmate"] = m
m.chan = chan`

const modifiedLua = `local names = {}
for _, b in ipairs(vim.api.nvim_list_bufs()) do
  if vim.bo[b].modified and vim.bo[b].buftype == "" and vim.bo[b].buflisted then
    names[#names + 1] = vim.api.nvim_buf_get_name(b)
  end
end
return names`
