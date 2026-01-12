package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/axgle/mahonia"
	"github.com/spf13/viper"
)

// ========== 重构配置结构体 ==========
// RouteConfig 单个路由的配置（路径+脚本）
type RouteConfig struct {
	Path       string `mapstructure:"path"`        // 接口路由（如/execute-script1）
	ScriptPath string `mapstructure:"script_path"` // 对应脚本路径
}

// Config 全局配置（端口+多路由）
type Config struct {
	Port   string        `mapstructure:"port"`   // 服务端口
	Routes []RouteConfig `mapstructure:"routes"` // 多路由配置
}

var config Config

// ========== 初始化配置（增加路由校验） ==========
func initConfig() error {
	// 读取配置文件
	viper.SetConfigName("config")
	viper.SetConfigType("yaml")
	viper.AddConfigPath(".")

	if err := viper.ReadInConfig(); err != nil {
		return fmt.Errorf("读取配置文件失败: %w", err)
	}

	// 解析配置到结构体
	if err := viper.Unmarshal(&config); err != nil {
		return fmt.Errorf("解析配置文件失败: %w", err)
	}

	// 校验全局端口
	if config.Port == "" {
		return fmt.Errorf("端口配置不能为空")
	}

	// 校验路由配置（非空、唯一、脚本存在）
	if len(config.Routes) == 0 {
		return fmt.Errorf("未配置任何路由，请在config.yaml中添加routes节点")
	}

	// 检查路由路径唯一性
	pathMap := make(map[string]bool)
	for _, route := range config.Routes {
		// 校验路由路径非空
		if route.Path == "" {
			return fmt.Errorf("路由配置错误：存在空的path字段")
		}
		// 校验路由路径唯一
		if pathMap[route.Path] {
			return fmt.Errorf("路由配置错误：路径%s重复定义", route.Path)
		}
		pathMap[route.Path] = true

		// 校验脚本路径非空且存在
		if route.ScriptPath == "" {
			return fmt.Errorf("路由%s配置错误：script_path不能为空", route.Path)
		}
		if _, err := os.Stat(route.ScriptPath); os.IsNotExist(err) {
			return fmt.Errorf("路由%s配置错误：脚本文件不存在 %s", route.Path, route.ScriptPath)
		}

		log.Printf("路由配置：%s → %s", route.Path, route.ScriptPath)
	}

	return nil
}

// ========== 编码转换（保留原有逻辑） ==========
func gbkToUtf8(s string) string {
	if s == "" {
		return ""
	}
	decoder := mahonia.NewDecoder("gbk")
	strReader := strings.NewReader(s)
	gbkReader := decoder.NewReader(strReader)

	utf8Bytes, err := io.ReadAll(gbkReader)
	if err != nil {
		return decoder.ConvertString(s)
	}
	return string(utf8Bytes)
}

// ========== 执行脚本（改为接收脚本路径参数） ==========
func executeScript(scriptPath string) (string, error) {
	log.Printf("准备执行脚本：%s", scriptPath)

	// 1分钟超时控制
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.CommandContext(ctx, "C:\\Windows\\System32\\cmd.exe", "/c", scriptPath)
		cmd.Dir = filepath.Dir(scriptPath) // 脚本所在目录为工作目录
	case "linux", "darwin":
		cmd = exec.CommandContext(ctx, "bash", scriptPath)
	default:
		return "", fmt.Errorf("不支持的操作系统: %s", runtime.GOOS)
	}

	// 读取脚本输出
	outputBytes, err := cmd.CombinedOutput()

	// 处理超时
	if ctx.Err() == context.DeadlineExceeded {
		return "", fmt.Errorf("脚本执行超时（超过1分钟）：%s", scriptPath)
	}

	// 编码转换（仅Windows）
	outputStr := string(outputBytes)
	if runtime.GOOS == "windows" {
		outputStr = gbkToUtf8(outputStr)
	}

	result := fmt.Sprintf("执行输出: %s", outputStr)
	if err != nil {
		return result, fmt.Errorf("脚本执行失败: %w", err)
	}

	return result, nil
}

// ========== 动态路由处理器（适配多脚本） ==========
// 生成单个路由的处理器（绑定对应的脚本路径）
func makeScriptHandler(scriptPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// 统一响应头
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		// 打印query参数
		log.Printf("请求参数: %s", r.URL.Query())
		// 仅允许GET/POST
		if r.Method != http.MethodGet && r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			json.NewEncoder(w).Encode(map[string]interface{}{
				"code":    405,
				"message": "不支持的请求方法，仅支持GET/POST",
				"data":    "",
			})
			return
		}

		// 执行当前路由绑定的脚本
		output, err := executeScript(scriptPath)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			json.NewEncoder(w).Encode(map[string]interface{}{
				"code":    500,
				"message": err.Error(),
				"data":    output,
			})
			return
		}

		// 执行成功
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"code":    200,
			"message": "脚本执行成功",
			"data":    output,
		})
	}
}

// ========== HTTP接口超时包装（保留原有逻辑） ==========
func withTimeout(h http.HandlerFunc, timeout time.Duration) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		timeoutChan := make(chan struct{})
		go func() {
			h(w, r)
			close(timeoutChan)
		}()

		select {
		case <-timeoutChan:
			return
		case <-time.After(timeout):
			w.WriteHeader(http.StatusInternalServerError)
			json.NewEncoder(w).Encode(map[string]interface{}{
				"code":    500,
				"message": "接口处理超时（超过1分钟）",
				"data":    "",
			})
			log.Printf("接口 %s %s 处理超时", r.Method, r.URL.Path)
		}
	}
}

// ========== 主函数（动态注册路由） ==========
func main() {
	// 初始化配置
	if err := initConfig(); err != nil {
		log.Fatalf("初始化配置失败: %v", err)
	}

	// 动态注册所有路由
	for _, route := range config.Routes {
		// 为每个路由绑定处理器+1分钟超时
		http.HandleFunc(route.Path, withTimeout(makeScriptHandler(route.ScriptPath), 60*time.Second))
		log.Printf("路由注册成功：%s", route.Path)
	}

	// 启动服务
	listenAddr := fmt.Sprintf(":%s", config.Port)
	log.Printf("服务启动成功，监听地址: http://localhost%s", listenAddr)
	log.Printf("共注册 %d 个接口路由", len(config.Routes))

	if err := http.ListenAndServe(listenAddr, nil); err != nil {
		log.Fatalf("服务启动失败: %v", err)
	}
}
