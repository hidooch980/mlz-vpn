module github.com/mlz-vpn/mlz-vpn/feeds

go 1.27.5

require github.com/mlz-vpn/mlz-vpn/engine v0.0.0

require go.yaml.in/yaml/v3 v3.0.6 // indirect

replace github.com/mlz-vpn/mlz-vpn/engine => ../engine
