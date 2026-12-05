package mcp

import (
	"fmt"
	"html"

	"github.com/gin-gonic/gin"
)

func renderAuthorizeForm(c *gin.Context, status int, errMsg, clientID, redirectURI, state, codeChallenge, codeChallengeMethod, scope string) {
	errBlock := ""
	if errMsg != "" {
		errBlock = fmt.Sprintf(`<div class="err">%s</div>`, html.EscapeString(errMsg))
	}
	page := fmt.Sprintf(`<!doctype html>
<html lang="ar" dir="rtl">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
<title>ربط AAMS مع Gemini (MCP)</title>
<link rel="icon" type="image/png" href="/icon.png" />
<style>
  body { font-family: system-ui, -apple-system, Segoe UI, Tahoma, sans-serif; background: #0f172a; color: #f8fafc; display: flex; align-items: center; justify-content: center; min-height: 100vh; margin: 0; padding: 16px; }
  .card { background: #1e293b; border: 1px solid #334155; border-radius: 16px; padding: 28px; max-width: 420px; width: 100%%; box-shadow: 0 20px 50px rgba(0,0,0,0.4); }
  h1 { margin: 0 0 8px; font-size: 20px; color: #f97316; }
  p { margin: 0 0 18px; font-size: 14px; color: #cbd5e1; line-height: 1.6; }
  .badge { background: rgba(249,115,22,0.14); color: #fdba74; border: 1px solid rgba(249,115,22,0.35); border-radius: 8px; padding: 10px 12px; font-size: 13px; margin-bottom: 18px; }
  label { display: block; font-size: 13px; margin-bottom: 6px; color: #e2e8f0; }
  input[type=text], input[type=password] { width: 100%%; box-sizing: border-box; padding: 11px 12px; border-radius: 10px; border: 1px solid #475569; background: #0f172a; color: #fff; font-size: 15px; margin-bottom: 14px; }
  button { width: 100%%; padding: 12px; border-radius: 10px; border: 0; background: #ea580c; color: #fff; font-weight: 700; font-size: 15px; cursor: pointer; }
  button:hover { background: #c2410c; }
  .err { background: rgba(239,68,68,0.18); border: 1px solid #ef4444; color: #fecaca; padding: 10px 12px; border-radius: 8px; margin-bottom: 14px; font-size: 13px; }
</style>
</head>
<body>
<div class="card">
  <h1>ربط نظام AAMS مع Gemini</h1>
  <p>سجّل دخولك بحسابك الإداري أو الإشرافي في AAMS لمنح Gemini صلاحية الاستعلام في إطار صلاحيات حسابك فقط.</p>
  <div class="badge">🔒 ملتزم تماماً بصلاحيات حسابك وفرعك في AAMS — كل استعلام أو إجراء يُسجّل في سجل التدقيق.</div>
  %s
  <form method="POST" action="/oauth/authorize">
    <input type="hidden" name="client_id" value="%s" />
    <input type="hidden" name="redirect_uri" value="%s" />
    <input type="hidden" name="state" value="%s" />
    <input type="hidden" name="code_challenge" value="%s" />
    <input type="hidden" name="code_challenge_method" value="%s" />
    <input type="hidden" name="scope" value="%s" />
    <label>اسم المستخدم أو البريد أو الجوال</label>
    <input type="text" name="login" required autocomplete="username" />
    <label>كلمة المرور</label>
    <input type="password" name="password" required autocomplete="current-password" />
    <button type="submit">تسجيل الدخول ومنح الصلاحية</button>
  </form>
</div>
</body>
</html>`,
		errBlock,
		html.EscapeString(clientID),
		html.EscapeString(redirectURI),
		html.EscapeString(state),
		html.EscapeString(codeChallenge),
		html.EscapeString(codeChallengeMethod),
		html.EscapeString(scope),
	)
	c.Data(status, "text/html; charset=utf-8", []byte(page))
}
