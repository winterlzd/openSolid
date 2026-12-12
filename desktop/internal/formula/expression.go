package formula

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxInputLen = 4096
	maxDepth    = 64
)

type tokenKind int

const (
	tokEOF tokenKind = iota
	tokNumber
	tokIdent
	tokPlus
	tokMinus
	tokMul
	tokDiv
	tokPow
	tokLParen
	tokRParen
	tokComma
)

type token struct {
	kind tokenKind
	text string
	num  float64
	pos  int
}

// Eval 解析并计算标量公式，返回毫米基准的 float64 结果。
// 未知变量通过 lookup 回调解析；lookup 为 nil 时，遇到非内置常量将返回错误。
func Eval(input string, lookup func(name string) (float64, error)) (float64, error) {
	if len(input) > maxInputLen {
		return 0, fmt.Errorf("表达式过长，最大允许 %d 字节", maxInputLen)
	}
	if strings.TrimSpace(input) == "" {
		return 0, errors.New("表达式不能为空")
	}

	tokens, err := tokenize(input)
	if err != nil {
		return 0, err
	}

	p := &parser{
		tokens: tokens,
		lookup: lookup,
	}
	val, err := p.parseExpr()
	if err != nil {
		return 0, err
	}
	if p.cur().kind != tokEOF {
		return 0, fmt.Errorf("表达式末尾存在多余符号 %q (位置 %d)", p.cur().text, p.cur().pos)
	}
	if err := checkFinite(val, "计算结果"); err != nil {
		return 0, err
	}
	if val == 0 {
		val = 0 // 避免返回 -0
	}
	return val, nil
}

func tokenize(input string) ([]token, error) {
	var tokens []token
	i := 0
	n := len(input)

	for i < n {
		r, size := utf8.DecodeRuneInString(input[i:])
		if r == utf8.RuneError && size == 1 {
			return nil, fmt.Errorf("包含无效的 UTF-8 字符 (位置 %d)", i)
		}
		if unicode.IsSpace(r) {
			i += size
			continue
		}

		start := i
		switch r {
		case '+':
			tokens = append(tokens, token{kind: tokPlus, text: "+", pos: start})
			i += size
		case '-':
			tokens = append(tokens, token{kind: tokMinus, text: "-", pos: start})
			i += size
		case '*':
			tokens = append(tokens, token{kind: tokMul, text: "*", pos: start})
			i += size
		case '/':
			tokens = append(tokens, token{kind: tokDiv, text: "/", pos: start})
			i += size
		case '^':
			tokens = append(tokens, token{kind: tokPow, text: "^", pos: start})
			i += size
		case '(':
			tokens = append(tokens, token{kind: tokLParen, text: "(", pos: start})
			i += size
		case ')':
			tokens = append(tokens, token{kind: tokRParen, text: ")", pos: start})
			i += size
		case ',':
			tokens = append(tokens, token{kind: tokComma, text: ",", pos: start})
			i += size
		default:
			if isASCIIDigit(r) || r == '.' {
				tok, nextIdx, err := scanNumber(input, i)
				if err != nil {
					return nil, err
				}
				tokens = append(tokens, tok)
				i = nextIdx
			} else if isIdentStart(r) {
				i += size
				for i < n {
					nr, ns := utf8.DecodeRuneInString(input[i:])
					if !isIdentPart(nr) {
						break
					}
					i += ns
				}
				tokens = append(tokens, token{
					kind: tokIdent,
					text: input[start:i],
					pos:  start,
				})
			} else {
				return nil, fmt.Errorf("无法识别的字符 %q (位置 %d)", string(r), start)
			}
		}
	}

	tokens = append(tokens, token{kind: tokEOF, pos: n})
	return tokens, nil
}

func scanNumber(input string, start int) (token, int, error) {
	n := len(input)
	i := start
	hasDigits := false

	for i < n && isASCIIDigit(rune(input[i])) {
		hasDigits = true
		i++
	}
	if i < n && input[i] == '.' {
		i++
		for i < n && isASCIIDigit(rune(input[i])) {
			hasDigits = true
			i++
		}
	}
	if !hasDigits {
		return token{}, 0, fmt.Errorf("无效的数字格式 %q (位置 %d)", input[start:i], start)
	}

	// 科学记数法: e/E 后接 (+/- 和数字) 或直接接数字
	if i < n && (input[i] == 'e' || input[i] == 'E') {
		if i+1 < n && (input[i+1] == '+' || input[i+1] == '-') {
			i += 2
			expDigits := 0
			for i < n && isASCIIDigit(rune(input[i])) {
				expDigits++
				i++
			}
			if expDigits == 0 {
				return token{}, 0, fmt.Errorf("无效的科学记数法 %q (位置 %d)", input[start:i], start)
			}
		} else if i+1 < n && isASCIIDigit(rune(input[i+1])) {
			i++
			for i < n && isASCIIDigit(rune(input[i])) {
				i++
			}
		}
	}

	numEnd := i
	if i < n && input[i] == '.' {
		return token{}, 0, fmt.Errorf("无效的数字格式，包含多余小数点 (位置 %d)", i)
	}

	val, err := strconv.ParseFloat(input[start:numEnd], 64)
	if err != nil {
		if errors.Is(err, strconv.ErrRange) {
			return token{}, 0, fmt.Errorf("数字超出表示范围 %q (位置 %d)", input[start:numEnd], start)
		}
		return token{}, 0, fmt.Errorf("无效的数字格式 %q (位置 %d)", input[start:numEnd], start)
	}
	if err := checkFinite(val, "数字"); err != nil {
		return token{}, 0, err
	}

	// 可选长度单位后缀 (统一换算为毫米)
	if i < n {
		r, _ := utf8.DecodeRuneInString(input[i:])
		if isIdentStart(r) {
			unitStart := i
			for i < n {
				nr, ns := utf8.DecodeRuneInString(input[i:])
				if !isIdentPart(nr) {
					break
				}
				i += ns
			}
			unitRaw := input[unitStart:i]
			factor, ok := unitFactorMM(unitRaw)
			if !ok {
				return token{}, 0, fmt.Errorf("不支持的长度单位后缀 %q (位置 %d)", unitRaw, unitStart)
			}
			val *= factor
			if err := checkFinite(val, "单位换算"); err != nil {
				return token{}, 0, err
			}
		}
	}

	return token{
		kind: tokNumber,
		text: input[start:i],
		num:  val,
		pos:  start,
	}, i, nil
}

func unitFactorMM(unit string) (float64, bool) {
	switch strings.ToLower(unit) {
	case "mm":
		return 1.0, true
	case "cm":
		return 10.0, true
	case "m":
		return 1000.0, true
	case "in":
		return 25.4, true
	default:
		return 0, false
	}
}

func isASCIIDigit(r rune) bool {
	return r >= '0' && r <= '9'
}

func isIdentStart(r rune) bool {
	return r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || unicode.Is(unicode.Han, r)
}

func isIdentPart(r rune) bool {
	return isIdentStart(r) || isASCIIDigit(r)
}

type parser struct {
	tokens []token
	pos    int
	depth  int
	lookup func(name string) (float64, error)
}

func (p *parser) cur() token {
	return p.tokens[p.pos]
}

func (p *parser) advance() token {
	tok := p.tokens[p.pos]
	if p.pos < len(p.tokens)-1 {
		p.pos++
	}
	return tok
}

func (p *parser) enterDepth() error {
	p.depth++
	if p.depth > maxDepth {
		return fmt.Errorf("表达式嵌套深度过大，最大允许 %d 层", maxDepth)
	}
	return nil
}

func (p *parser) leaveDepth() {
	p.depth--
}

// expr := addExpr
func (p *parser) parseExpr() (float64, error) {
	return p.parseAdd()
}

// addExpr := mulExpr ( ('+' | '-') mulExpr )*
func (p *parser) parseAdd() (float64, error) {
	left, err := p.parseMul()
	if err != nil {
		return 0, err
	}
	for {
		switch p.cur().kind {
		case tokPlus:
			p.advance()
			right, err := p.parseMul()
			if err != nil {
				return 0, err
			}
			left += right
			if err := checkFinite(left, "加法运算"); err != nil {
				return 0, err
			}
		case tokMinus:
			p.advance()
			right, err := p.parseMul()
			if err != nil {
				return 0, err
			}
			left -= right
			if err := checkFinite(left, "减法运算"); err != nil {
				return 0, err
			}
		default:
			return left, nil
		}
	}
}

// mulExpr := unaryExpr ( ('*' | '/') unaryExpr )*
func (p *parser) parseMul() (float64, error) {
	left, err := p.parseUnary()
	if err != nil {
		return 0, err
	}
	for {
		switch p.cur().kind {
		case tokMul:
			p.advance()
			right, err := p.parseUnary()
			if err != nil {
				return 0, err
			}
			left *= right
			if err := checkFinite(left, "乘法运算"); err != nil {
				return 0, err
			}
		case tokDiv:
			p.advance()
			right, err := p.parseUnary()
			if err != nil {
				return 0, err
			}
			if right == 0 {
				return 0, errors.New("除零错误: 除数不能为 0")
			}
			left /= right
			if err := checkFinite(left, "除法运算"); err != nil {
				return 0, err
			}
		default:
			return left, nil
		}
	}
}

// unaryExpr := ('+' | '-') unaryExpr | powExpr
func (p *parser) parseUnary() (float64, error) {
	switch p.cur().kind {
	case tokPlus:
		if err := p.enterDepth(); err != nil {
			return 0, err
		}
		defer p.leaveDepth()
		p.advance()
		return p.parseUnary()
	case tokMinus:
		if err := p.enterDepth(); err != nil {
			return 0, err
		}
		defer p.leaveDepth()
		p.advance()
		v, err := p.parseUnary()
		if err != nil {
			return 0, err
		}
		return -v, nil
	default:
		return p.parsePow()
	}
}

// powExpr := primaryExpr ( '^' unaryExpr )?
// 右结合，且 -2^2 == -(2^2) == -4，2^-2 == 2^(-2) == 0.25。
func (p *parser) parsePow() (float64, error) {
	base, err := p.parsePrimary()
	if err != nil {
		return 0, err
	}
	if p.cur().kind == tokPow {
		if err := p.enterDepth(); err != nil {
			return 0, err
		}
		defer p.leaveDepth()
		p.advance()
		exp, err := p.parseUnary()
		if err != nil {
			return 0, err
		}
		if base == 0 && exp < 0 {
			return 0, errors.New("幂运算除零错误: 0 不能进行负次幂运算")
		}
		if base < 0 && math.Trunc(exp) != exp {
			return 0, errors.New("幂运算越域: 负数不能进行非整数次幂运算")
		}
		res := math.Pow(base, exp)
		if err := checkFinite(res, "幂运算"); err != nil {
			return 0, err
		}
		return res, nil
	}
	return base, nil
}

// primaryExpr := NUMBER | IDENT '(' args ')' | IDENT | '(' expr ')'
func (p *parser) parsePrimary() (float64, error) {
	tok := p.cur()
	switch tok.kind {
	case tokNumber:
		p.advance()
		return tok.num, nil

	case tokLParen:
		if err := p.enterDepth(); err != nil {
			return 0, err
		}
		defer p.leaveDepth()
		p.advance()
		if p.cur().kind == tokRParen {
			return 0, fmt.Errorf("括号内不能为空 (位置 %d)", tok.pos)
		}
		val, err := p.parseExpr()
		if err != nil {
			return 0, err
		}
		if p.cur().kind != tokRParen {
			return 0, fmt.Errorf("缺少右括号 ')' (匹配位置 %d 的 '(')", tok.pos)
		}
		p.advance()
		return val, nil

	case tokIdent:
		p.advance()
		if p.cur().kind == tokLParen {
			return p.parseCall(tok)
		}
		return p.resolveIdent(tok)

	case tokEOF:
		return 0, fmt.Errorf("表达式不完整，在位置 %d 缺少操作数", tok.pos)
	default:
		return 0, fmt.Errorf("意外的符号 %q (位置 %d)", tok.text, tok.pos)
	}
}

func (p *parser) parseCall(nameTok token) (float64, error) {
	if err := p.enterDepth(); err != nil {
		return 0, err
	}
	defer p.leaveDepth()

	lparen := p.advance() // consume '('
	if p.cur().kind == tokRParen {
		return 0, fmt.Errorf("函数 %q 缺少参数 (位置 %d)", nameTok.text, lparen.pos)
	}

	var args []float64
	for {
		arg, err := p.parseExpr()
		if err != nil {
			return 0, err
		}
		args = append(args, arg)
		if p.cur().kind == tokComma {
			p.advance()
			if p.cur().kind == tokRParen {
				return 0, fmt.Errorf("函数 %q 参数列表存在多余逗号 (位置 %d)", nameTok.text, p.cur().pos)
			}
			continue
		}
		if p.cur().kind != tokRParen {
			return 0, fmt.Errorf("函数 %q 缺少右括号 ')' (位置 %d)", nameTok.text, p.cur().pos)
		}
		p.advance()
		break
	}

	return evalFunc(nameTok.text, args)
}

func (p *parser) resolveIdent(tok token) (float64, error) {
	if strings.EqualFold(tok.text, "pi") {
		return math.Pi, nil
	}
	if p.lookup == nil {
		return 0, fmt.Errorf("未定义变量 %q", tok.text)
	}
	val, err := p.lookup(tok.text)
	if err != nil {
		return 0, fmt.Errorf("解析变量 %q 失败: %w", tok.text, err)
	}
	if err := checkFinite(val, fmt.Sprintf("变量 %q", tok.text)); err != nil {
		return 0, err
	}
	return val, nil
}

func evalFunc(name string, args []float64) (float64, error) {
	switch strings.ToLower(name) {
	case "sqrt":
		if len(args) != 1 {
			return 0, fmt.Errorf("函数 sqrt 需要 1 个参数，但传入了 %d 个", len(args))
		}
		if args[0] < 0 {
			return 0, errors.New("sqrt 函数参数越域: 不能对负数开平方")
		}
		return math.Sqrt(args[0]), nil

	case "abs":
		if len(args) != 1 {
			return 0, fmt.Errorf("函数 abs 需要 1 个参数，但传入了 %d 个", len(args))
		}
		return math.Abs(args[0]), nil

	case "min":
		if len(args) < 2 {
			return 0, fmt.Errorf("函数 min 至少需要 2 个参数，但传入了 %d 个", len(args))
		}
		m := args[0]
		for _, v := range args[1:] {
			if v < m {
				m = v
			}
		}
		return m, nil

	case "max":
		if len(args) < 2 {
			return 0, fmt.Errorf("函数 max 至少需要 2 个参数，但传入了 %d 个", len(args))
		}
		m := args[0]
		for _, v := range args[1:] {
			if v > m {
				m = v
			}
		}
		return m, nil

	case "sin":
		if len(args) != 1 {
			return 0, fmt.Errorf("函数 sin 需要 1 个参数，但传入了 %d 个", len(args))
		}
		return math.Sin(args[0] * math.Pi / 180.0), nil

	case "cos":
		if len(args) != 1 {
			return 0, fmt.Errorf("函数 cos 需要 1 个参数，但传入了 %d 个", len(args))
		}
		return math.Cos(args[0] * math.Pi / 180.0), nil

	case "tan":
		if len(args) != 1 {
			return 0, fmt.Errorf("函数 tan 需要 1 个参数，但传入了 %d 个", len(args))
		}
		rem := math.Abs(math.Remainder(args[0], 180.0))
		if math.Abs(rem-90.0) < 1e-12 {
			return 0, errors.New("tan 函数参数越域: 角度不能为 90° 的奇数倍")
		}
		res := math.Tan(args[0] * math.Pi / 180.0)
		if err := checkFinite(res, "tan 函数"); err != nil {
			return 0, err
		}
		return res, nil

	default:
		return 0, fmt.Errorf("不支持的函数 %q", name)
	}
}

func checkFinite(v float64, context string) error {
	if math.IsNaN(v) {
		return fmt.Errorf("%s产生无效数值 (NaN)", context)
	}
	if math.IsInf(v, 0) {
		return fmt.Errorf("%s发生数值溢出 (Inf)", context)
	}
	return nil
}
