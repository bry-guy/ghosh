-- Local Echo Hints (OSC 7600) for Neovim: lets the terminal draw insert-mode
-- typing at once over a slow link. Needs nvim_ui_send (0.12 or later).
local M = {}

local ASK = "\27]7600;?\27\\"
local OFF = "\27]7600;-\27\\"

local on = false
local hinted = false
local last

local function send(s)
  vim.api.nvim_ui_send(s)
end

local function off()
  if hinted then
    hinted, last = false, nil
    send(OFF)
  end
end

-- Characters that do more than insert themselves: those that start an
-- insert-mode mapping (autopairs, "jk" for Esc), and closers that reindent the
-- line.
local function special(before)
  local set = {}
  for _, maps in ipairs({ vim.api.nvim_get_keymap("i"), vim.api.nvim_buf_get_keymap(0, "i") }) do
    for _, m in ipairs(maps) do
      if m.lhsraw:find("^[^%c\128]") then -- 128 starts a special key
        set[vim.fn.strcharpart(m.lhsraw, 0, 1)] = true
      end
    end
  end
  if before:match("^%s*$") and (vim.bo.cindent or vim.bo.smartindent or vim.bo.indentexpr ~= "") then
    for c in ("{}()[]#:"):gmatch(".") do
      set[c] = true
    end
  end
  return table.concat(vim.tbl_keys(set))
end

-- What typed text looks like when there is none before the caret to copy.
local function pen()
  local hl = vim.api.nvim_get_hl(0, { name = "Normal", link = false })
  local s = "\27[m"
  for code, name in pairs({ [38] = "fg", [48] = "bg" }) do
    local c = hl[name]
    if vim.o.termguicolors then
      if c then
        s = s .. ("\27[%d;2;%d;%d;%dm"):format(code, math.floor(c / 65536), math.floor(c / 256) % 256, c % 256)
      end
    elseif hl["cterm" .. name] then
      s = s .. ("\27[%d;5;%dm"):format(code, hl["cterm" .. name])
    end
  end
  return s
end

local function hint()
  local mode = vim.api.nvim_get_mode().mode
  if (mode ~= "i" and mode ~= "ic" and mode ~= "R") or vim.fn.reg_recording() ~= "" then
    return off()
  end
  local line = vim.api.nvim_get_current_line()
  local col = vim.api.nvim_win_get_cursor(0)[2]
  local before, after = line:sub(1, col), line:sub(col + 1)
  if after:find("\t") or vim.wo.rightleft or #line > 2000 then
    return off()
  end
  local info = vim.fn.getwininfo(vim.api.nvim_get_current_win())[1]
  local text = vim.fn.wincol() - 1 - info.textoff -- cells of this row left of the caret
  local room = info.width - vim.fn.wincol() + 1
  if vim.bo.textwidth > 0 then
    room = math.min(room, vim.bo.textwidth - vim.fn.virtcol(".") + 2)
  end
  local a = vim.fn.strdisplaywidth(after)
  if text < 0 or room < 1 or a >= room then
    return off()
  end
  if text == 0 and after == "" and vim.fn.virtcol(".") > 1 then
    return off() -- the line fills its row, and the next row is still another line's
  end
  -- Backspace takes a tab or an indent in one go.
  local plain = before:match("[^\t]*$")
  local b = math.min(text, vim.fn.strdisplaywidth(plain))
  if before:match("^%s*$") then
    b = 0
  end
  local first, wrapped = "", nil -- the first word of a wrapped row
  if vim.wo.wrap and vim.wo.linebreak and vim.fn.virtcol(".") - 1 > text then
    local lnum = vim.fn.line(".")
    local y = vim.fn.screenpos(0, lnum, col + 1).row
    wrapped = col
    while wrapped > 0 and vim.fn.screenpos(0, lnum, wrapped).row == y do
      wrapped = wrapped - 1
    end
    local breaks = "[" .. vim.o.breakat:gsub("%W", "%%%0") .. "]"
    local row = line:sub(wrapped + 1)
    first = row:sub(1, (row:find(breaks) or #row + 1) - 1)
    if y == 0 or col == wrapped and not line:sub(col, col):find(breaks) then
      return off()
    end
  end
  local ops = mode == "R" and "r" or "ibmd"
  local x = special(before)
  if wrapped then
    -- The row's first word goes to the row above if it gets shorter.
    local at = col - wrapped
    if at == 0 or at < #first then
      x = x .. vim.o.breakat:gsub("%c", "")
    end
    if at <= #first then
      ops = ops:gsub("[bd]", "")
    else
      b = math.min(b, vim.fn.strdisplaywidth(line:sub(wrapped + #first + 1, col)))
    end
  end
  if vim.wo.list then
    local show = vim.opt_local.listchars:get()
    if show.space or show.multispace or show.lead or show.leadmultispace or show.leadtab then
      return off()
    end
    if show.trail then
      return off() -- unhidden by someone; see hide_trail
    end
  end
  local s = ("\27]7600;b=%d:a=%d:w=%d:o=%s"):format(b, a, room, ops)
  if x ~= "" then
    s = s .. ":x=" .. vim.base64.encode(x)
  end
  s = s .. "\27\\"
  hinted, last = true, s
  -- The pen is nvim's to manage: set it only around the hint.
  send("\27" .. "7" .. pen() .. s .. "\27" .. "8")
end

-- 'listchars' can draw a space at the end of the line as another character,
-- which then changes back as text follows it. Leave that out while inserting.
local hidden

local function hide_trail()
  local win = vim.api.nvim_get_current_win()
  if on and not hidden and vim.wo.list and vim.opt_local.listchars:get().trail then
    hidden = { win = win, was = vim.api.nvim_get_option_value("listchars", { win = win, scope = "local" }) }
    vim.opt_local.listchars:remove("trail")
  end
end

local function show_trail()
  if hidden and vim.api.nvim_win_is_valid(hidden.win) then
    vim.api.nvim_set_option_value("listchars", hidden.was, { win = hidden.win, scope = "local" })
  end
  hidden = nil
end

local queued = false
local function later()
  if not on or queued then
    return
  end
  queued = true
  vim.schedule(function()
    queued = false
    if vim.api.nvim_get_mode().mode:find("^[iR]") then
      hide_trail()
    end
    vim.cmd.redraw() -- the hint must follow its frame
    hint()
  end)
end

function M.setup()
  if not vim.api.nvim_ui_send then
    return
  end
  local group = vim.api.nvim_create_augroup("leh", {})
  vim.api.nvim_create_autocmd("TermResponse", {
    group = group,
    callback = function(ev)
      local seq = type(ev.data) == "table" and ev.data.sequence or ev.data
      if type(seq) == "string" and seq:find("^\27%]7600;v=") then
        on = true
        later()
      end
    end,
  })
  vim.api.nvim_create_autocmd({
    "InsertEnter", "CursorMovedI", "TextChangedI", "TextChangedP", "WinScrolled", "VimResized", "CompleteChanged",
  }, { group = group, callback = later })
  vim.api.nvim_create_autocmd({ "InsertLeave", "VimLeavePre", "VimSuspend", "CmdlineEnter" }, { group = group, callback = off })
  vim.api.nvim_create_autocmd({ "InsertLeave", "WinLeave", "VimLeavePre" }, { group = group, callback = show_trail })
  vim.api.nvim_create_autocmd("UIEnter", { group = group, callback = function() send(ASK) end })
  vim.api.nvim_create_autocmd("VimResume", { group = group, callback = function() send(ASK) end })
  if #vim.api.nvim_list_uis() > 0 then
    send(ASK)
  end
end

return M
