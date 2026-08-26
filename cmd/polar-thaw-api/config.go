package main

import (
	"flag"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
)

type config struct {
	addr      string
	database  string
	selfCheck bool
}

func parseConfig(args []string) (config, error) {
	defaultAddr := "127.0.0.1:19081"
	if portText := strings.TrimSpace(os.Getenv("PORT")); portText != "" {
		port, err := strconv.Atoi(portText)
		if err != nil || port < 1 || port > 65535 {
			return config{}, fmt.Errorf("PORT 必须是 1 至 65535 的端口号")
		}
		defaultAddr = net.JoinHostPort("127.0.0.1", portText)
	}
	flags := flag.NewFlagSet("polar-thaw-api", flag.ContinueOnError)
	var cfg config
	flags.StringVar(&cfg.addr, "addr", defaultAddr, "HTTP 监听地址")
	flags.StringVar(&cfg.database, "db", "polar-thaw.db", "SQLite 数据库路径")
	flags.BoolVar(&cfg.selfCheck, "self-check", false, "执行真实 HTTP 闭环自检并退出")
	if err := flags.Parse(args); err != nil {
		return config{}, err
	}
	if flags.NArg() != 0 {
		return config{}, fmt.Errorf("不接受位置参数")
	}
	if err := validateAddress(cfg.addr); err != nil {
		return config{}, err
	}
	if cfg.selfCheck {
		cfg.database = "file:polar-thaw-self-check?mode=memory&cache=shared"
	}
	return cfg, nil
}

func validateAddress(addr string) error {
	host, portText, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("-addr 必须是 host:port: %w", err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("-addr 端口必须在 1 至 65535 之间")
	}
	if strings.EqualFold(host, "localhost") {
		return nil
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("出于样品数据安全要求，-addr 必须使用回环地址")
	}
	return nil
}
