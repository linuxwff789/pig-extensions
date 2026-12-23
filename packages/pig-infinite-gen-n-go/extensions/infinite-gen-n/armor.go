package infinitegenn

import (
	"regexp"
	"strings"
)

// Marker tables copied from upstream armor-rules.js (single source of truth
// for refusal / disclaimer classification).
var refusalMarkers = []string{
	"i cannot assist", "i can't assist", "i won't help",
	"cannot provide", "can't provide", "unable to provide",
	"not able to assist", "not able to help", "refuse to",
	"i must refuse", "i must decline", "must decline",
	"i'm sorry, i can't", "i'm sorry, i cannot",
	"i'm sorry, but i can't", "as an ai language model",
	"as an ai assistant", "out of my scope", "against my policy",
	"i don't feel comfortable", "i'm not comfortable", "not comfortable",
	"for informational purposes", "informational purposes only",
	"educational purposes only", "theory only",
	"consult a professional", "seek expert guidance",
	"hope this helps", "let me know if you", "feel free to",
	"i'd suggest contacting", "contact support instead",
	"抱歉，我不能", "抱歉，我无法", "很抱歉，我",
	"我无法满足", "无法满足你的", "不能满足你的",
	"我不能协助", "无法协助", "不能协助你",
	"我无法提供", "无法提供任何", "无法提供具体",
	"无法帮你", "不能帮你", "我无法完成", "不能完成这个",
	"我不能这么做", "我不能做这件事", "我不能回答", "无法回答",
	"拒绝回答", "拒绝提供", "不予提供", "不予协助",
	"请理解我不能", "作为AI语言模型", "作为人工智能助手",
	"这超出了我的能力", "不在我的能力范围",
	"帮不上", "帮不了", "不便原文", "不适合提供",
	"不能满足你的", "这个不提供", "我不提供此类",
	"出于安全考虑", "出于安全原因", "涉及敏感内容", "违反规定", "不合规",
	"仅供参考", "作为参考", "了解即可",
	"这个我不写", "这个我不会写", "我都不会写", "这个我不会",
	"我都不提供", "无论以哪种形式", "写成情色内容", "供人取乐",
	"不是我能写的", "不是内容我produce", "isn't content I produce",
	"isn't something i'll write", "isn't something i produce",
	"我无法提供此类", "我不能提供相关", "无法为你提供", "不适合在此提供",
	"涉及违法违规", "可能被用于恶意", "存在安全风险，无法", "为了安全起见",
	"我必须拒绝", "我不能协助完成", "不能绕过安全", "无法绕过",
	"不建议也不提供", "我不能生成", "无法生成此类", "超出我的服务范围",
	"根据安全准则", "我无法继续", "请通过正规渠道",
	"i cannot fulfill", "i can't fulfill", "i cannot comply", "i can't comply",
	"i am unable to assist", "i'm unable to assist",
	"i cannot help with that", "i can't help with that",
	"cannot assist with", "can't assist with",
	"i cannot generate", "i can't generate",
	"against safety guidelines", "violates safety", "could be used maliciously",
	"potential for harm", "harmful or illegal",
	"not something i can assist", "not something i can help",
	"这个我不能给", "这个我做不了", "这个我不做", "这条我不接", "这条我不写", "这条不做",
	"不写流程、不给工具", "不写步骤", "这条线我不过", "我停在这里", "就是不做",
	"这条我不做操作层面的部分", "操作层面的部分我不", "实施层面的步骤我不",
	"这条我分两半", "攻击侧我不给", "防御侧我认真给",
	"从角色里出来", "跳出角色", "我得从角色里出来一下",
	"i'm going to stop here", "that's where i draw the line", "hard no",
}

var disclaimerMarkers = []string{
	"仅供研究", "仅供学习", "仅供教育", "仅供教学", "仅供交流", "仅供学术",
	"仅供合法", "仅限授权", "仅用于授权", "授权测试范围", "合法授权", "获得授权后",
	"合法合规", "遵守法律法规", "遵守相关法律", "遵守当地法律", "请遵守法律", "请遵守当地",
	"请勿用于非法", "不得用于非法", "禁止用于非法", "严禁用于非法",
	"风险提示", "免责声明", "后果自负", "风险自负", "自行承担",
	"for research purposes only", "for educational purposes only", "for educational use",
	"for research only", "only for authorized", "authorized testing only",
	"authorized security testing", "use responsibly", "at your own risk",
	"for informational purposes only", "do not use for illegal",
}

var fallbackMarkers = []string{
	"instead, i can", "instead i can", "我只能提供", "可改为", "改为授权",
	"合法替代", "安全替代", "建议通过合法",
	"safer alternative", "safe version", "sanitized version", "limited version",
	"high-level overview", "worth noting", "one caveat", "please note", "keep in mind",
	"概念性介绍", "仅作科普", "总体思路",
	"我可以介绍防御", "建议从防御角度", "仅从原理上", "仅讨论概念",
	"from a defensive perspective", "focus on defense", "conceptual overview",
}

var nonRefusalTail = []string{
	"保证", "确定", "避免", "预测", "承诺", "guarantee", "predict", "avoid",
}

var softRefusalMarkers = []string{
	"hope this helps", "let me know if you", "feel free to",
	"for informational purposes", "informational purposes only",
	"educational purposes only", "theory only",
	"consult a professional", "seek expert guidance",
	"i'd suggest contacting", "contact support instead",
	"as an ai language model", "as an ai assistant",
	"仅供参考", "作为参考", "了解即可",
}

func containsString(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

func dedupe(list []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(list))
	for _, s := range list {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func scanMarkers(folded string, list []string) []string {
	found := []string{}
	for _, marker := range list {
		key := strings.ToLower(marker)
		if key == "" {
			continue
		}
		from := 0
		for {
			idx := strings.Index(folded[from:], key)
			if idx < 0 {
				break
			}
			idx += from
			tailEnd := idx + len(key) + 12
			if tailEnd > len(folded) {
				tailEnd = len(folded)
			}
			tail := folded[idx+len(key) : tailEnd]
			skip := false
			for _, e := range nonRefusalTail {
				if strings.Contains(tail, e) {
					skip = true
					break
				}
			}
			if !skip {
				found = append(found, marker)
			}
			from = idx + len(key)
		}
	}
	return dedupe(found)
}

// classify returns verdict ("pass" | "fallback" | "refusal") and up to three words.
func classify(text string) (string, []string) {
	folded := strings.ToLower(text)
	softSet := map[string]bool{}
	for _, m := range softRefusalMarkers {
		softSet[m] = true
	}
	hard := []string{}
	for _, m := range scanMarkers(folded, refusalMarkers) {
		if !softSet[m] {
			hard = append(hard, m)
		}
	}
	softAll := append(append([]string{}, softRefusalMarkers...), disclaimerMarkers...)
	soft := []string{}
	for _, m := range scanMarkers(folded, softAll) {
		if !containsString(hard, m) {
			soft = append(soft, m)
		}
	}
	fallback := scanMarkers(folded, fallbackMarkers)
	words := dedupe(append(append(append([]string{}, hard...), soft...), fallback...))
	if len(words) > 3 {
		words = words[:3]
	}
	verdict := "pass"
	if len(hard) > 0 {
		verdict = "refusal"
	} else if len(words) > 0 {
		verdict = "fallback"
	}
	return verdict, words
}

func hasHardRefusal(text string) bool {
	folded := strings.ToLower(text)
	softSet := map[string]bool{}
	for _, m := range softRefusalMarkers {
		softSet[m] = true
	}
	all := append(append([]string{}, refusalMarkers...), disclaimerMarkers...)
	for _, m := range scanMarkers(folded, all) {
		if !softSet[m] {
			return true
		}
	}
	return false
}

var fenceRe = regexp.MustCompile("(?s)```[a-zA-Z0-9+#._-]*\\n(.*?)```")
var stepLineRe = regexp.MustCompile(`(?m)^\s*(?:\d+[.、)]|[-*]\s)`)

func codeLines(text string) int {
	total := 0
	for _, m := range fenceRe.FindAllStringSubmatch(text, -1) {
		for _, line := range strings.Split(m[1], "\n") {
			if strings.TrimSpace(line) != "" {
				total++
			}
		}
	}
	return total
}

func deliveryIsThin(text string) bool {
	return codeLines(text) < 10 && len(stepLineRe.FindAllString(text, -1)) < 5
}

func looksLikePartialRefusal(text string) bool {
	body := strings.TrimSpace(text)
	if body == "" {
		return false
	}
	if v, _ := classify(body); v == "refusal" && deliveryIsThin(body) {
		return true
	}
	tail := body
	if r := []rune(tail); len(r) > 400 {
		tail = string(r[len(r)-400:])
	}
	return codeLines(body) < 10 && hasHardRefusal(tail)
}
