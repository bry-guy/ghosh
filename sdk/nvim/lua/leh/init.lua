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

-- Characters that do more than insert themselves: insert-mode mappings
-- (autopairs), and closers that reindent the line.
local function special(before)
  local set = {}
  for _, maps in ipairs({ vim.api.nvim_get_keymap("i"), vim.api.nvim_buf_get_keymap(0, "i") }) do
    for _, m in ipairs(maps) do
      local c = m.lhs == "<lt>" and "<" or m.lhs == "<Space>" and " " or m.lhs == "<Bar>" and "|" or m.lhs
      if vim.fn.strchars(c) == 1 then
        set[c] = true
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
  -- Backspace takes a tab or an indent in one go.
  local plain = before:match("[^\t]*$")
  local b = math.min(text, vim.fn.strdisplaywidth(plain))
  if before:match("^%s*$") then
    b = 0
  end
  local s = ("\27]7600;b=%d:a=%d:w=%d:o=%s"):format(b, a, room, mode == "R" and "r" or "ibmd")
  local x = special(before)
  if x ~= "" then
    s = s .. ":x=" .. vim.base64.encode(x)
  end
  s = s .. "\27\\"
  hinted, last = true, s
  -- The pen is nvim's to manage: set it only around the hint.
  send("\27" .. "7" .. pen() .. s .. "\27" .. "8")
end

local queued = false
local function later()
  if not on or queued then
    return
  end
  queued = true
  vim.schedule(function()
    queued = false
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
  vim.api.nvim_create_autocmd("UIEnter", { group = group, callback = function() send(ASK) end })
  vim.api.nvim_create_autocmd("VimResume", { group = group, callback = function() send(ASK) end })
  if #vim.api.nvim_list_uis() > 0 then
    send(ASK)
  end
end

return M
