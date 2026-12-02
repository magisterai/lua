module magisterai/lua/tools/reference

go 1.26.0

require (
	github.com/Shopify/go-lua v0.0.0-20261007132305-3f823f845ff9
	github.com/yuin/gopher-lua v1.1.2
	magisterai/lua v0.0.0
)

replace magisterai/lua => ../..

replace github.com/yuin/gopher-lua => ../../refrences/gopher-lua

replace github.com/Shopify/go-lua => ../../refrences/shopify-go-lua
