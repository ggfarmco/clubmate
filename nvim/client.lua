local cmd, root, here = ...
local fork = assert(loadfile(here .. "/fork.lua"))(here)

local first_wait, last_wait, steady = 200, 5000, 5000
local light_size, light_sniff = 5 * 1024 * 1024, 8000
local C = {
  instance = vim.text.hexencode(vim.uv.random(16)),
  wait = first_wait,
  reviews = {},
  tabs = {},
}
package.loaded["clubmate.client"] = C

local group = vim.api.nvim_create_augroup("clubmate_client", { clear = true })
local requests, notices = {}, {}

local function file_in_front()
  local buf = vim.api.nvim_get_current_buf()
  local path = vim.api.nvim_buf_get_name(buf)
  if vim.bo[buf].buftype == "" and path:sub(1, 1) == "/" then
    return path
  end
end

local function review_in_front()
  local tab = vim.api.nvim_get_current_tabpage()
  for id, at in pairs(C.tabs) do
    if at == tab then
      return id
    end
  end
end

local function report(always)
  local path, review = file_in_front() or C.path, review_in_front()
  if not C.ready or not (path or review or C.review) or (path == C.path and review == C.review and not always) then
    return
  end
  if C.rpc.notify("editor/active", { path = path, review = review }) then
    C.path, C.review = path, review
  end
end

local function failed(err)
  vim.notify("Clubmate: " .. tostring(err), vim.log.levels.ERROR)
end

local function is_light(path)
  local stat = vim.uv.fs_stat(path)
  if not stat or stat.type ~= "file" then
    return false
  end
  if stat.size > light_size then
    return true
  end
  local fd = vim.uv.fs_open(path, "r", 0)
  if not fd then
    return false
  end
  local head = vim.uv.fs_read(fd, light_sniff, 0) or ""
  vim.uv.fs_close(fd)
  return head:find("\0", 1, true) ~= nil
end

local function leave_float()
  local floats = function(win)
    return vim.api.nvim_win_get_config(win).relative ~= ""
  end
  if not floats(0) then
    return
  end
  local wins = vim.api.nvim_tabpage_list_wins(0)
  table.insert(wins, 1, vim.fn.win_getid(vim.fn.winnr("#")))
  for _, win in ipairs(wins) do
    if win ~= 0 and not floats(win) then
      vim.cmd.stopinsert()
      return vim.api.nvim_set_current_win(win)
    end
  end
end

local function is_diff(tab)
  local lib = package.loaded["diffview.lib"]
  return type(lib) == "table" and lib.tabpage_to_view(tab) ~= nil
end

local function takes_files(win)
  return vim.bo[vim.api.nvim_win_get_buf(win)].buftype == ""
    and vim.api.nvim_win_get_config(win).relative == ""
    and not vim.wo[win].diff
    and not (vim.fn.exists("+winfixbuf") == 1 and vim.wo[win].winfixbuf)
end

local function go_to_file_window()
  leave_float()
  local here = vim.api.nvim_get_current_tabpage()
  if not is_diff(here) and takes_files(0) then
    return
  end
  local tabs = vim.api.nvim_list_tabpages()
  local last = tabs[vim.fn.tabpagenr("#")]
  for _, tab in ipairs(vim.list_extend({ here, last }, tabs)) do
    if not is_diff(tab) then
      local wins = vim.api.nvim_tabpage_list_wins(tab)
      table.insert(wins, 1, vim.api.nvim_tabpage_get_win(tab))
      for _, win in ipairs(wins) do
        if takes_files(win) then
          return vim.api.nvim_set_current_win(win)
        end
      end
    end
  end
  if is_diff(here) then
    vim.cmd.tabnew()
  end
end

local function holds_unsaved(path)
  local real = vim.uv.fs_realpath(path)
  return vim.bo.modified and real ~= nil and vim.uv.fs_realpath(vim.api.nvim_buf_get_name(0)) == real
end

local function edit(path)
  if holds_unsaved(path) then
    return
  end
  if not is_light(path) then
    vim.cmd.edit(vim.fn.fnameescape(path))
    vim.b.clubmate_light = nil
    return
  end
  vim.cmd({ cmd = "edit", args = { vim.fn.fnameescape(path) }, mods = { noautocmd = true, noswapfile = true } })
  vim.cmd("setlocal syntax=off")
  vim.b.clubmate_light = true
end

local function place_cursor(line, col)
  if line <= 0 then
    return
  end
  local row = math.min(line, vim.api.nvim_buf_line_count(0))
  local byte = 0
  if col > 0 then
    local len = #vim.api.nvim_buf_get_lines(0, row - 1, row, false)[1]
    byte = math.max(0, math.min(col, len) - 1)
  end
  vim.api.nvim_win_set_cursor(0, { row, byte })
  vim.cmd("normal! zz")
end

requests["editor/open"] = function(p)
  local ok, err = pcall(function()
    go_to_file_window()
    edit(p.path)
    place_cursor(p.line or 0, p.col or 0)
  end)
  report(false)
  if not ok then
    error(err, 0)
  end
end

local function entries(items, from, count)
  local out = {}
  for i = from, math.min(#items, from + count - 1) do
    local it = items[i]
    out[#out + 1] = { filename = it.path, lnum = it.line, col = it.col or 0, text = it.text or "" }
  end
  return out
end

requests["editor/locations"] = function(p)
  local title, items = p.title or "", p.items
  local budget, target = 40e6, 10e6
  C.list = (C.list or 0) + 1
  local list, pos, size, opened = C.list, 1, 50, false
  vim.fn.setqflist({}, " ", { title = title })
  local id = vim.fn.getqflist({ id = 0 }).id
  local function incomplete()
    pcall(vim.fn.setqflist, {}, "a", { id = id, title = title .. " (incomplete)" })
  end
  local function fill()
    local start = vim.uv.hrtime()
    while pos <= #items and vim.uv.hrtime() - start < budget do
      local chunk = entries(items, pos, size)
      local t = vim.uv.hrtime()
      if vim.fn.setqflist({}, "a", { id = id, items = chunk }) == -1 then
        pos = #items + 1
        return
      end
      pos = pos + #chunk
      size = math.max(1, math.min(1000, math.floor(#chunk * target / math.max(vim.uv.hrtime() - t, 1))))
      if not opened then
        opened = true
        go_to_file_window()
        vim.cmd.copen()
        vim.cmd.wincmd("p")
      end
    end
  end
  local function step()
    if C.list ~= list then
      return incomplete()
    end
    local ok, err = pcall(fill)
    if not ok then
      incomplete()
      return failed("quickfix: " .. tostring(err))
    end
    if pos <= #items then
      vim.schedule(step)
    end
  end
  vim.schedule(step)
end

requests["editor/selection"] = function()
  local buf = vim.api.nvim_get_current_buf()
  if vim.bo[buf].buftype ~= "" then
    return nil
  end
  local mode = vim.api.nvim_get_mode().mode
  local visual = mode == "v" or mode == "V" or mode == "\22"
  local a = vim.fn.getpos(visual and "v" or "'<")
  local b = vim.fn.getpos(visual and "." or "'>")
  if a[2] == 0 or b[2] == 0 then
    return nil
  end
  if a[2] > b[2] or (a[2] == b[2] and a[3] > b[3]) then
    a, b = b, a
  end
  local kind = visual and mode or vim.fn.visualmode()
  if kind == "" then
    kind = "v"
  end
  local text = table.concat(vim.fn.getregion(a, b, { type = kind }), "\n")
  return { path = vim.api.nvim_buf_get_name(buf), startLine = a[2], endLine = b[2], text = text }
end

requests["editor/unsaved"] = function(p)
  local paths = {}
  for _, b in ipairs(vim.api.nvim_list_bufs()) do
    local path = vim.api.nvim_buf_get_name(b)
    if vim.bo[b].modified and vim.bo[b].buftype == "" and vim.bo[b].buflisted and not (p.root and path == "") then
      paths[#paths + 1] = path
    end
  end
  return { paths = paths }
end

notices["editor/reload"] = function()
  local autoread = vim.o.autoread
  vim.o.autoread = true
  for _, b in ipairs(vim.api.nvim_list_bufs()) do
    if vim.api.nvim_buf_is_loaded(b) and vim.bo[b].buftype == "" and not vim.bo[b].modified then
      local path = vim.api.nvim_buf_get_name(b)
      local empty = vim.api.nvim_buf_line_count(b) == 1 and vim.api.nvim_buf_get_lines(b, 0, 1, false)[1] == ""
      if not empty then
        pcall(vim.cmd, "silent! checktime " .. b)
      elseif path ~= "" and vim.uv.fs_stat(path) then
        pcall(vim.api.nvim_buf_call, b, function()
          vim.cmd("silent! edit")
        end)
      end
    end
  end
  vim.o.autoread = autoread
  local id = review_in_front()
  local view = id and not C.reviews[id].head and require("diffview.lib").tabpage_to_view(C.tabs[id])
  if view then
    view:update_files()
  end
end

local filters = { "code", "tests", "generated", "reviewed" }
local sync

local function told(value, err)
  if err ~= nil then
    error(err, 0)
  end
  return value
end

local function globs(kind)
  local ok, config = pcall(function()
    return require("diffview.config").get_config().file_panel.filters[kind].extend
  end)
  return ok and config or {}
end

local function send_review(panel, id)
  local sendable = require("diffview.review.panel").sendable
  if sendable and sendable(panel) == 0 then
    return vim.notify("No open comments to send")
  end
  if not C.ready then
    return vim.notify("Clubmate is not connected", vim.log.levels.ERROR)
  end
  C.rpc.request("review/send", { id = id }, function(err)
    if err then
      vim.schedule(function()
        vim.notify(err.message, vim.log.levels.ERROR)
      end)
    end
  end)
end

local function follow(panel, id)
  if panel.clubmate then
    return
  end
  panel.clubmate = true
  local toggle = panel.toggle_filter
  panel.toggle_filter = function(...)
    toggle(...)
    vim.schedule(sync)
  end
  if panel.host then
    panel.host.send = function()
      send_review(panel, id)
    end
  end
end

local function open_reviews()
  local api = package.loaded["diffview.clubmate"]
  if type(api) ~= "table" or type(api.reviews) ~= "function" then
    return {}, {}
  end
  local list = api.reviews()
  if not list then
    return nil
  end
  local open, tabs = {}, {}
  for _, r in ipairs(list) do
    local host = r.host
    local view = host and host.id and require("diffview.lib").tabpage_to_view(r.tab)
    if view then
      follow(view.panel, host.id)
      local on, shown = api.filters(r.tab) or {}, {}
      for _, kind in ipairs(filters) do
        if on[kind] and on[kind].shown then
          shown[#shown + 1] = kind
        end
      end
      tabs[host.id] = r.tab
      open[host.id] = {
        id = host.id,
        state = "open",
        worktree = host.worktree,
        baseName = host.base,
        base = view.left and view.left.commit or r.base,
        head = host.head ~= "" and host.head or nil,
        scope = host.scope,
        shown = shown,
        tests = globs("tests"),
        generated = globs("generated"),
      }
    end
  end
  return open, tabs
end

sync = function()
  if C.leaving then
    return
  end
  local open, tabs = open_reviews()
  if not open then
    return
  end
  local was = C.reviews
  C.reviews, C.tabs = open, tabs
  if C.ready then
    for id, r in pairs(open) do
      if not vim.deep_equal(was[id], r) then
        C.rpc.notify("review/state", r)
      end
    end
    for id, r in pairs(was) do
      if not open[id] then
        C.rpc.notify("review/state", vim.tbl_extend("force", r, { state = "closed" }))
      end
    end
  end
  report(false)
end

local function put_about(api, tab, about)
  local text = { subtitle = "", base = "", changes = "", recipient = "", card = "", title = "", tab = "", sent = 0, about = {} }
  told(api.set_meta(tab, vim.tbl_extend("force", text, about or {})))
end

local function open_review(api, p)
  local tab = told(api.open({
    cwd = p.worktree,
    base = p.base,
    head = p.head,
    labels = p.labels,
    scope = p.scope and p.scope.id,
    host = { id = p.id, worktree = p.worktree, base = p.baseName, head = p.head or "", scope = p.scope },
  }))
  if not tab or tab == 0 then
    error("diffview returned no review tab", 0)
  end
  if p.layout then
    told(api.set_layout(p.layout, tab))
  end
  return tab
end

requests["review/show"] = function(p)
  local api = fork.review_api(p.scope and 5 or 4)
  sync()
  leave_float()
  local tab, now = C.tabs[p.id], C.reviews[p.id]
  if tab and (now.base ~= p.base or now.head ~= p.head) then
    C.reviews[p.id], C.tabs[p.id] = nil, nil
    told(api.close(tab))
    tab = nil
  end
  tab = tab or open_review(api, p)
  vim.api.nvim_set_current_tabpage(tab)
  put_about(api, tab, p.about)
  if p.file and api.select then
    api.select(p.file, tab)
  end
  sync()
end

requests["review/close"] = function(p)
  local tab = C.tabs[p.id]
  if tab then
    told(fork.api(4).close(tab))
  end
  sync()
end

notices["review/about"] = function(p)
  if C.tabs[p.id] then
    put_about(fork.api(4), C.tabs[p.id], p.about)
  end
end

notices["review/layout"] = function(p)
  if C.tabs[p.id] then
    told(fork.api(4).set_layout(p.layout, C.tabs[p.id]))
  end
end

local function serve(method, params)
  local run = requests[method]
  if not run then
    return nil, vim.lsp.rpc.rpc_response_error(-32601, "unknown method " .. method)
  end
  local ok, result = pcall(run, params)
  if not ok then
    return nil, vim.lsp.rpc.rpc_response_error(-32603, tostring(result))
  end
  if result == nil then
    return vim.NIL
  end
  return result
end

local start

local function again()
  vim.defer_fn(start, C.wait)
  C.wait = math.min(C.wait * 2, last_wait)
end

local function greet(rpc)
  local v = vim.version()
  local hello = {
    protocol = 1,
    editor = { name = "Neovim", version = ("%d.%d.%d"):format(v.major, v.minor, v.patch) },
    instance = C.instance,
    roots = { root },
    capabilities = { "open", "locations", "selection", "unsaved", "reload", "review" },
  }
  local open, tabs = open_reviews()
  if open then
    C.reviews, C.tabs = open, tabs
    hello.reviews = vim.tbl_values(open)
  end
  rpc.request("initialize", hello, function(err, result)
    if rpc ~= C.rpc then
      return
    end
    if err then
      return rpc.terminate()
    end
    C.ready, C.path, C.review = true, nil, nil
    vim.g.clubmate_nrev = type(result) == "table" and result.nrev or nil
    report(true)
    sync()
    vim.defer_fn(function()
      if rpc == C.rpc and C.ready then
        C.wait = first_wait
      end
    end, steady)
  end)
end

start = function()
  local ok, rpc = pcall(vim.lsp.rpc.start, { cmd, "editor" }, {
    server_request = serve,
    notification = function(method, params)
      if notices[method] then
        local ok, err = pcall(notices[method], params)
        if not ok then
          failed(err)
        end
      end
    end,
    on_error = function() end,
    on_exit = function()
      vim.schedule(function()
        C.rpc, C.ready = nil, false
        again()
      end)
    end,
  }, { cwd = "/" })
  if not ok then
    return again()
  end
  C.rpc = rpc
  greet(rpc)
end

vim.api.nvim_create_autocmd({ "BufEnter", "TabEnter", "TabClosed" }, {
  group = group,
  callback = function()
    vim.schedule(sync)
  end,
})
vim.api.nvim_create_autocmd("User", {
  group = group,
  pattern = { "DiffviewViewOpened", "DiffviewViewClosed" },
  callback = function()
    vim.schedule(sync)
  end,
})
vim.api.nvim_create_autocmd("User", {
  group = group,
  pattern = { "DiffviewReviewedToggled", "NrevReviewedRestored", "NrevCommentsChanged" },
  callback = function()
    if C.ready and not C.leaving then
      for _, r in pairs(C.reviews) do
        C.rpc.notify("review/state", r)
      end
    end
  end,
})
vim.api.nvim_create_autocmd("VimLeavePre", {
  group = group,
  callback = function()
    C.leaving = true
  end,
})
vim.api.nvim_create_autocmd("FocusGained", {
  group = group,
  callback = function()
    report(true)
  end,
})

start()
