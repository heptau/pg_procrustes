-- Headless test of the Neovim plugin:
--   PG_PROCRUSTES_BIN=/path/to/pg_procrustes nvim --headless -u NONE -l tests/nvim_test.lua
vim.opt.runtimepath:prepend(vim.fn.getcwd())
vim.cmd("runtime plugin/pg_procrustes.lua")

local pg = require("pg_procrustes")
pg.setup({ bin = assert(os.getenv("PG_PROCRUSTES_BIN"), "PG_PROCRUSTES_BIN is not set") })

local errors = {}
vim.notify = function(msg)
  table.insert(errors, msg)
end

local dir = vim.fn.tempname()
vim.fn.mkdir(dir, "p")
vim.fn.writefile({ "reserved_keywords:", "  case: upper" }, dir .. "/.pg_procrustes.yaml")

local failed = 0
local function check(name, input, command, want)
  vim.cmd("enew!")
  vim.api.nvim_buf_set_name(0, dir .. "/" .. name:gsub("%W", "_") .. ".sql")
  vim.api.nvim_buf_set_lines(0, 0, -1, false, input)
  vim.cmd(command)
  local got = vim.api.nvim_buf_get_lines(0, 0, -1, false)
  if not vim.deep_equal(got, want) then
    failed = failed + 1
    print(("FAIL %s: got %s, want %s"):format(name, vim.inspect(got), vim.inspect(want)))
  end
end

check("whole buffer", { "select 1;", "", "select 2;" }, "PgProcrustesFormat", { "SELECT 1;", "", "SELECT 2;" })
check("range", { "select 1;", "select 2;" }, "2PgProcrustesFormat", { "select 1;", "SELECT 2;" })
assert(#errors == 0, vim.inspect(errors))

check("syntax error keeps the buffer", { "select from from;" }, "PgProcrustesFormat", { "select from from;" })
if #errors ~= 1 then
  failed = failed + 1
  print("FAIL a syntax error is reported once: " .. vim.inspect(errors))
end

if failed > 0 then
  os.exit(1)
end
print("nvim plugin: ok")
