package = "hello"
version = "1.0-1"
source = { url = "git://example.com/hello" }
dependencies = { "lua >= 5.1", "luasocket >= 3.0" }
build = { type = "builtin", modules = { hello = "hello.lua" } }
