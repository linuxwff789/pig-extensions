package fetchplugin

import (
	"strconv"
	"strings"

	sdk "github.com/Pi-in-Go/PiG/extensions/sdk"
)

func Extension() *sdk.Extension {
	e := sdk.New("fetch")

	e.RegisterTool(sdk.ToolDefinition{
		Name:  "web_fetch",
		Label: "Web Fetch",
		Description: "抓取网页正文或回答问题。自动路由：本地 curl → obscura stealth 无头浏览器 → DeepSeek read_url；" +
			"也支持 GitHub 仓库浅克隆/raw/issue、缓存 id 续读、截断省 token。默认输出截断并提示 id，可用 cacheRead 续读或 find 过滤。",
		PromptSnippet: "web_fetch 抓网页/GitHub 仓库内容；被截断时用返回的 id 配合 offset/find 续读。",
		PromptGuidelines: []string{
			"web_fetch 默认截断到约 16000 字符并返回缓存 id；需要更多内容时用 web_fetch 的 offset 或 web_cache_read，不要重复抓取同一 URL。",
			"查某个关键词在长页面中的位置用 find，而不是把整页塞进上下文。",
			"已知被墙/登录墙站点会失败，必要时换 lane=deepseek 或 browser。",
		},
		Parameters: sdk.Schema{
			"type": "object",
			"properties": map[string]any{
				"url":        map[string]any{"type": "string", "description": "要抓取的 URL"},
				"urls":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "多个 URL（与 url 二选一）"},
				"question":   map[string]any{"type": "string", "description": "让 DeepSeek 读了页面后回答的问题（类似 --ask）"},
				"lane":       map[string]any{"type": "string", "enum": []string{"auto", "curl", "browser", "deepseek"}, "description": "强制作抓取 lane，默认 auto"},
				"dump":       map[string]any{"type": "string", "enum": []string{"markdown", "text", "html", "links"}, "description": "输出格式，默认 markdown"},
				"timeout":    map[string]any{"type": "number", "description": "单页超时秒数，默认 60"},
				"maxChars":   map[string]any{"type": "number", "description": "输出字符上限，默认 16000；0 不限"},
				"full":       map[string]any{"type": "boolean", "description": "不截断输出（等价 maxChars=0）"},
				"offset":     map[string]any{"type": "number", "description": "从第 N 字符开始显示"},
				"limit":      map[string]any{"type": "number", "description": "最多显示 N 字符"},
				"find":       map[string]any{"type": "string", "description": "只显示匹配词的行（±1 行，带行号）"},
				"noCache":    map[string]any{"type": "boolean", "description": "忽略缓存重新抓取"},
				"outputPath": map[string]any{"type": "string", "description": "把完整内容写入本地文件（不截断）"},
			},
		},
		Execute: func(ctx sdk.Context, params map[string]any) (any, error) {
			args := []string{}
			url, _ := params["url"].(string)
			urls := stringSlice(params["urls"])
			if url != "" {
				urls = append([]string{url}, urls...)
			}
			if len(urls) == 0 {
				return sdk.ToolResult{Content: "web_fetch 需要 url 或 urls", IsError: true}, nil
			}
			appendOpt := func(flag string, v any) {
				if s, ok := v.(string); ok && s != "" {
					args = append(args, flag, s)
				}
			}
			appendOpt("--ask", params["question"])
			appendOpt("--lane", params["lane"])
			appendOpt("--dump", params["dump"])
			if f, ok := number(params["timeout"]); ok && f > 0 {
				args = append(args, "--timeout", strconv.Itoa(int(f)))
			}
			if f, ok := number(params["maxChars"]); ok {
				args = append(args, "--max-chars", strconv.Itoa(int(f)))
			}
			if b, _ := params["full"].(bool); b {
				args = append(args, "--full")
			}
			if f, ok := number(params["offset"]); ok && f > 0 {
				args = append(args, "--offset", strconv.Itoa(int(f)))
			}
			if f, ok := number(params["limit"]); ok && f > 0 {
				args = append(args, "--limit", strconv.Itoa(int(f)))
			}
			appendOpt("--find", params["find"])
			if b, _ := params["noCache"].(bool); b {
				args = append(args, "--no-cache")
			}
			appendOpt("-o", params["outputPath"])
			args = append(args, urls...)
			// 首次使用自动安装 obscura（已有本地路径则瞬间完成）。
			_, _ = ensureObscura(false)
			return runFetch(ctx, args, timeoutMs(params, 300000))
		},
	})

	e.RegisterTool(sdk.ToolDefinition{
		Name:  "web_search",
		Label: "Web Search",
		Description: "用 DeepSeek 官方 deepseek_web_search 搜索网页，返回去重后的标题/URL/摘要并缓存；可 --with-content 自动抓前 3 条正文摘要。",
		PromptSnippet: "web_search 搜索网页；需要正文时设 withContent=true。",
		Parameters: sdk.Schema{
			"type": "object",
			"properties": map[string]any{
				"query":       map[string]any{"type": "string", "description": "搜索查询"},
				"results":     map[string]any{"type": "number", "description": "返回条数，默认 8"},
				"withContent": map[string]any{"type": "boolean", "description": "搜索后自动抓取前 3 条结果正文摘要"},
				"maxChars":    map[string]any{"type": "number", "description": "输出字符上限，默认 16000"},
			},
			"required": []string{"query"},
		},
		Execute: func(ctx sdk.Context, params map[string]any) (any, error) {
			q, _ := params["query"].(string)
			if q == "" {
				return sdk.ToolResult{Content: "web_search 需要 query", IsError: true}, nil
			}
			args := []string{"--search", q}
			if f, ok := number(params["results"]); ok && f > 0 {
				args = append(args, "--results", strconv.Itoa(int(f)))
			}
			if b, _ := params["withContent"].(bool); b {
				args = append(args, "--with-content")
			}
			if f, ok := number(params["maxChars"]); ok {
				args = append(args, "--max-chars", strconv.Itoa(int(f)))
			}
			return runFetch(ctx, args, timeoutMs(params, 300000))
		},
	})

	e.RegisterTool(sdk.ToolDefinition{
		Name:  "web_source_check",
		Label: "Web Source Check",
		Description: "为一条断言收集逐句引文证据：抓取所给 URL（不给 URL 时先搜索取前 5 个来源），" +
			"按词面匹配抽取带行号和分数的引文，总证据上限 4000 字符。只做确定性抽取，不做语义结论。",
		Parameters: sdk.Schema{
			"type": "object",
			"properties": map[string]any{
				"claim":    map[string]any{"type": "string", "description": "要核对的断言/问题"},
				"urls":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "证据来源 URL；省略时先搜索"},
				"maxChars": map[string]any{"type": "number", "description": "输出字符上限"},
			},
			"required": []string{"claim"},
		},
		Execute: func(ctx sdk.Context, params map[string]any) (any, error) {
			claim, _ := params["claim"].(string)
			if claim == "" {
				return sdk.ToolResult{Content: "web_source_check 需要 claim", IsError: true}, nil
			}
			args := []string{"--check", claim}
			if f, ok := number(params["maxChars"]); ok {
				args = append(args, "--max-chars", strconv.Itoa(int(f)))
			}
			args = append(args, stringSlice(params["urls"])...)
			_, _ = ensureObscura(false)
			return runFetch(ctx, args, timeoutMs(params, 300000))
		},
	})

	e.RegisterTool(sdk.ToolDefinition{
		Name:  "web_cache_read",
		Label: "Web Cache Read",
		Description: "读取之前 web_fetch/web_search 缓存的内容片段（按 id 前缀、offset、limit、find），避免重复抓取。",
		Parameters: sdk.Schema{
			"type": "object",
			"properties": map[string]any{
				"id":         map[string]any{"type": "string", "description": "缓存 id（可用前缀，至少 4 位十六进制）"},
				"offset":     map[string]any{"type": "number", "description": "起始字符偏移"},
				"limit":      map[string]any{"type": "number", "description": "读取字符数"},
				"find":       map[string]any{"type": "string", "description": "只显示匹配词的行（±1 行）"},
				"maxChars":   map[string]any{"type": "number", "description": "输出字符上限，默认 16000"},
				"outputPath": map[string]any{"type": "string", "description": "写入文件"},
			},
			"required": []string{"id"},
		},
		Execute: func(ctx sdk.Context, params map[string]any) (any, error) {
			id, _ := params["id"].(string)
			if id == "" {
				return sdk.ToolResult{Content: "web_cache_read 需要 id", IsError: true}, nil
			}
			args := []string{"--id", id}
			if f, ok := number(params["offset"]); ok && f > 0 {
				args = append(args, "--offset", strconv.Itoa(int(f)))
			}
			if f, ok := number(params["limit"]); ok && f > 0 {
				args = append(args, "--limit", strconv.Itoa(int(f)))
			}
			if s, _ := params["find"].(string); s != "" {
				args = append(args, "--find", s)
			}
			if f, ok := number(params["maxChars"]); ok {
				args = append(args, "--max-chars", strconv.Itoa(int(f)))
			}
			if s, _ := params["outputPath"].(string); s != "" {
				args = append(args, "-o", s)
			}
			return runFetch(ctx, args, timeoutMs(params, 60000))
		},
	})

	e.Command("fetch", "查看 fetch 插件状态（脚本/obscura）；/fetch install 重新安装 obscura", func(ctx sdk.Context, args string) error {
		force := false
		switch args {
		case "install", "update", "reinstall":
			force = true
		}
		st, err := ensureObscura(force)
		if err != nil {
			ctx.Notify("fetch: "+err.Error(), "warning")
		}
		lines := []string{
			"fetch 插件状态",
			"脚本: " + scriptPath(),
			"缓存: " + cacheDir(),
		}
		if st.Dir != "" {
			lines = append(lines, "obscura: "+st.Dir+" ("+st.Version+")")
		} else {
			lines = append(lines, "obscura: 未安装（curl/DeepSeek lane 仍可用）")
		}
		ctx.Notify(joinLines(lines), "info")
		return nil
	})

	e.OnSessionStart(func(ctx sdk.Context, _ map[string]any) (any, error) {
		if _, err := writeScript(); err != nil {
			ctx.SetStatus("fetch", "fetch plugin error: "+err.Error())
			return nil, nil
		}
		if st, _ := findExistingObscura(); st.Dir == "" {
			ctx.SetStatus("fetch", "fetch: obscura 未安装（运行 /fetch install 或首次抓取时自动下载）")
		}
		return nil, nil
	})

	return e
}

func stringSlice(v any) []string {
	var out []string
	switch xs := v.(type) {
	case []any:
		for _, x := range xs {
			if s, ok := x.(string); ok && s != "" {
				out = append(out, s)
			}
		}
	case []string:
		for _, s := range xs {
			if s != "" {
				out = append(out, s)
			}
		}
	case string:
		if xs != "" {
			out = append(out, xs)
		}
	}
	return out
}

func number(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case int32:
		return float64(n), true
	}
	return 0, false
}

func timeoutMs(params map[string]any, def float64) float64 {
	if f, ok := number(params["timeoutMs"]); ok && f >= 5000 {
		if f > 900000 {
			return 900000
		}
		return f
	}
	return def
}

func runFetch(ctx sdk.Context, args []string, timeout float64) (any, error) {
	path, err := writeScript()
	if err != nil {
		return sdk.ToolResult{Content: "fetch 插件初始化失败: " + err.Error(), IsError: true}, nil
	}
	bash := resolveBash()
	if bash == "" {
		return sdk.ToolResult{Content: "找不到 bash", IsError: true}, nil
	}
	res, err := ctx.ExecWithOptions(bash, append([]string{path}, args...), sdk.ExecOptions{Timeout: timeout})
	if err != nil {
		return sdk.ToolResult{Content: "fetch 执行失败: " + err.Error(), IsError: true}, nil
	}
	if res == nil {
		return sdk.ToolResult{Content: "fetch 执行失败: 空结果", IsError: true}, nil
	}
	var b strings.Builder
	b.WriteString(strings.TrimRight(res.Stdout, "\n"))
	if s := strings.TrimSpace(res.Stderr); s != "" {
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString("[stderr]\n")
		b.WriteString(s)
	}
	isErr := res.ExitCode != 0 || res.Killed
	if res.Killed {
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString("[fetch] 执行超时被终止")
	}
	if b.Len() == 0 {
		b.WriteString("（无输出）")
	}
	return sdk.ToolResult{Content: b.String(), IsError: isErr}, nil
}
