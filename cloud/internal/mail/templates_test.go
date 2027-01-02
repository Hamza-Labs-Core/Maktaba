package mail

import (
	"context"
	"errors"
	"html"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

const arabic = "ابتثجحخدذرزسشصضطظعغفقكلمنهوي"

var links = regexp.MustCompile(`https?://[^\s"<>]+`)

func TestTemplatesInEnglishAndArabic(t *testing.T) {
	tpl := Templates{WebURL: "https://app.example.test/"}
	const tok = "a+b/c=&<x>"
	q := url.QueryEscape(tok)
	mails := map[string]func(lang string) (Message, string){
		KindVerifyEmail: func(l string) (Message, string) {
			return tpl.VerifyEmail(l, "a@example.test", tok), "/verify-email?token=" + q
		},
		KindPasswordReset: func(l string) (Message, string) {
			return tpl.PasswordReset(l, "a@example.test", tok), "/reset-password?token=" + q
		},
		KindAlreadyRegistered: func(l string) (Message, string) { return tpl.AlreadyRegistered(l, "a@example.test"), "/sign-in" },
		KindTest:              func(l string) (Message, string) { return tpl.Test(l, "a@example.test"), "/sign-in" },
	}
	if len(NoticeKinds()) < 7 {
		t.Fatalf("notices: %v", NoticeKinds())
	}
	for _, k := range NoticeKinds() {
		mails[k] = func(l string) (Message, string) {
			m, ok := tpl.Notice(l, "a@example.test", k)
			if !ok {
				t.Fatalf("no notice %s", k)
			}
			return m, "/billing"
		}
	}
	for kind, build := range mails {
		en, path := build(LangEN)
		ar, _ := build(LangAR)
		for lang, m := range map[string]Message{LangEN: en, LangAR: ar} {
			if m.Kind != kind || m.To != "a@example.test" || m.Lang != lang || m.Subject == "" || strings.ContainsAny(m.Subject, "\r\n") {
				t.Errorf("%s %s: %+v", kind, lang, m)
			}
			if !strings.Contains(m.Body, "https://app.example.test"+path+"\n") {
				t.Errorf("%s %s: no link in the text: %q", kind, lang, m.Body)
			}
			if !strings.Contains(m.HTML, `href="`+html.EscapeString("https://app.example.test"+path)+`"`) {
				t.Errorf("%s %s: no link in the HTML", kind, lang)
			}
			// nothing is loaded from anywhere, and every link is the web app's
			for _, bad := range []string{"<img", "<script", "<link", "url(", "@import", "http://"} {
				if strings.Contains(m.HTML, bad) {
					t.Errorf("%s %s: the HTML holds %s", kind, lang, bad)
				}
			}
			for _, l := range append(links.FindAllString(m.HTML, -1), links.FindAllString(m.Body, -1)...) {
				if !strings.HasPrefix(l, "https://app.example.test/") || strings.HasPrefix(l, "https://app.example.test//") {
					t.Errorf("%s %s: links to %s", kind, lang, l)
				}
			}
		}
		if !strings.Contains(en.HTML, `<html lang="en" dir="ltr">`) || !strings.Contains(ar.HTML, `<html lang="ar" dir="rtl">`) ||
			!strings.Contains(ar.HTML, `<body dir="rtl"`) {
			t.Errorf("%s: direction", kind)
		}
		if !strings.ContainsAny(ar.Subject, arabic) || !strings.ContainsAny(ar.Body, arabic) || strings.ContainsAny(en.Subject+en.Body, arabic) {
			t.Errorf("%s: languages: %q / %q", kind, en.Subject, ar.Subject)
		}
		if len(strings.Split(en.Body, "\n\n")) != len(strings.Split(ar.Body, "\n\n")) {
			t.Errorf("%s: the two languages say different things", kind)
		}
	}
	if _, ok := tpl.Notice(LangEN, "a@example.test", "nope"); ok {
		t.Error("a notice of no kind")
	}
}

// The mail to an address that has an account: calm words, and both its links can be clicked.
func TestAlreadyRegistered(t *testing.T) {
	const forgot = "https://app.example.test/forgot-password"
	tpl := Templates{WebURL: "https://app.example.test/"}
	for lang, want := range map[string]struct{ subject, first, link, text string }{
		LangEN: {"Your Maktaba Cloud account",
			"A sign-up request was made for this address, which already has a Maktaba Cloud account.",
			"Choose a new one", "Forgot your password? Choose a new one: " + forgot},
		LangAR: {"حسابك في سحابة مكتبة",
			"تم إرسال طلب إنشاء حساب بهذا العنوان، ولديك حساب في سحابة مكتبة بالفعل.",
			"اختر كلمة جديدة", "نسيت كلمة مرورك؟ اختر كلمة جديدة: " + forgot},
	} {
		m := tpl.AlreadyRegistered(lang, "a@example.test")
		if m.Subject != want.subject || !strings.HasPrefix(m.Body, want.first+"\n\n") {
			t.Errorf("%s: %q: %q", lang, m.Subject, m.Body)
		}
		if !strings.Contains(m.Body, "\n\n"+want.text+"\n\n") {
			t.Errorf("%s: no address to choose a new password in the text: %q", lang, m.Body)
		}
		if !regexp.MustCompile(`<a href="` + regexp.QuoteMeta(forgot) + `"[^>]*>` + want.link + `</a>`).MatchString(m.HTML) {
			t.Errorf("%s: the forgot-password link is not a link: %s", lang, m.HTML)
		}
		if strings.Count(m.HTML, forgot) != 1 {
			t.Errorf("%s: the forgot-password address is shown bare: %s", lang, m.HTML)
		}
	}
}

// An inbox's preview is the mail's first words, hidden at the top of the body, not its header.
func TestThePreheader(t *testing.T) {
	tpl := Templates{WebURL: "https://app.example.test"}
	notice, _ := tpl.Notice(LangAR, "a@example.test", "payment_failed")
	for name, c := range map[string]struct {
		m    Message
		want string
	}{
		"confirm": {tpl.VerifyEmail(LangEN, "a@example.test", "t"), "Confirm your email to finish setting up your Maktaba Cloud account."},
		"notice":  {notice, notices["payment_failed"].body.ar},
		"both":    {Both("a@example.test", "moderation_x", "S", "One <b>\n\ntwo", "واحد"), "One &lt;b&gt;"},
	} {
		_, body, _ := strings.Cut(c.m.HTML, "<body")
		_, body, _ = strings.Cut(body, ">")
		if want := `<div style="display:none;max-height:0;overflow:hidden;mso-hide:all">` + c.want + `</div>`; !strings.HasPrefix(body, want) {
			t.Errorf("%s: the body does not begin with %q: %.300s", name, want, body)
		}
	}
}

// A link goes into the HTML escaped, whatever the web app's address holds.
func TestTheLinkIsEscaped(t *testing.T) {
	m := Templates{WebURL: `https://app.example.test/"><b>&x=1`}.PasswordReset(LangEN, "a@example.test", "t")
	if strings.Contains(m.HTML, `"><b>`) || !strings.Contains(m.HTML, `href="https://app.example.test/&#34;&gt;&lt;b&gt;&amp;x=1/reset-password?token=t"`) {
		t.Errorf("%s", m.HTML)
	}
}

// The moderation mails: both languages in one, each in its own direction, and escaped.
func TestBothLanguages(t *testing.T) {
	m := Both("a@example.test", "moderation_x", "S", "One <b>\ntwo", "واحد")
	if m.Body != "One <b>\ntwo\n\n———\n\nواحد" {
		t.Errorf("%q", m.Body)
	}
	if !strings.Contains(m.HTML, `<div lang="ar" dir="rtl"`) || !strings.Contains(m.HTML, "One &lt;b&gt;<br>two") {
		t.Errorf("%s", m.HTML)
	}
}

func TestLang(t *testing.T) {
	for in, want := range map[string]string{"ar": "ar", "AR-eg": "ar", "en-GB": "en", "fr": "", "": "", "arz": ""} {
		if got := Lang(in); got != want {
			t.Errorf("Lang(%q) = %q", in, got)
		}
	}
	if Pick("", "ar") != "ar" || Pick("fr", "") != "en" || Pick("ar", "en") != "ar" {
		t.Error("Pick")
	}
}

func TestGuard(t *testing.T) {
	rec := &Recorder{}
	g := Guard{Next: rec, Allow: []string{"@Maktaba.tv", "delivered@resend.dev"}, Prefix: "[QA]"}
	for to, ok := range map[string]bool{"a@maktaba.tv": true, "A@MAKTABA.TV": true, "delivered@resend.dev": true,
		"other@resend.dev": false, "a@sub.maktaba.tv": false, "a@evilmaktaba.tv": false, "a@maktaba.tv.evil.test": false,
		"ci-e2e-1@example.com": false, "nobody": false, "a@maktaba.tv@example.com": false} {
		err := g.Send(context.Background(), Message{To: to, Subject: "S"})
		if (err == nil) != ok || (!ok && !errors.Is(err, ErrSuppressed)) {
			t.Errorf("%s: %v", to, err)
		}
	}
	if len(rec.Sent) != 3 || rec.Sent[0].Subject != "[QA] S" {
		t.Errorf("%+v", rec.Sent)
	}
	if err := (Guard{Next: rec}).Send(context.Background(), Message{To: "anyone@example.test", Subject: "S"}); err != nil {
		t.Error(err)
	}
	if rec.Sent[3].Subject != "S" {
		t.Errorf("%+v", rec.Sent[3])
	}
	// a name nobody has is never mailed, on a list or not
	for to, ok := range map[string]bool{"ci-e2e-1@example.com": false, "a@EXAMPLE.org": false, "a@sub.example.net": false, "a@x.test": false,
		"a@x.invalid": false, "a@localhost": false, "a@example.com.": false, "a@myexample.com": true, "a@example.company": true, "a@maktaba.tv": true} {
		if (Guard{Next: rec, NoReserved: true}).Allows(to) != ok {
			t.Errorf("reserved: %s", to)
		}
	}
	if (Guard{Allow: []string{"@example.com"}, NoReserved: true}).Allows("a@example.com") {
		t.Error("a list gives a name to nobody")
	}
	for e, ok := range map[string]bool{"a@example.test": true, "@example.test": true, "example.test": false, "@": false, "": false, "X <a@b.test>": false} {
		if (ParseAllow(e) == nil) != ok {
			t.Errorf("ParseAllow(%q)", e)
		}
	}
}

// The mails wear maktaba.tv's brand: the text wordmark in the mail's language on the navy band,
// the brass button; the plain-text part stays plain.
func TestTheMailsAreBranded(t *testing.T) {
	tpl := Templates{WebURL: "https://app.example.test"}
	for lang, name := range map[string][2]string{LangEN: {"Maktaba", "Cloud"}, LangAR: {"مكتبة", "السحابية"}} {
		m := tpl.VerifyEmail(lang, "a@example.test", "t")
		for _, want := range []string{">" + name[0] + "</span>", ">" + name[1] + "</span>", "background:" + navy, "border-bottom:3px solid " + brass,
			"background:" + brass + ";color:" + onBrass} {
			if !strings.Contains(m.HTML, want) {
				t.Errorf("%s: no %q in the HTML", lang, want)
			}
		}
		if strings.Contains(m.Body, "<") || strings.Contains(m.Body, "style=") {
			t.Errorf("%s: the text part holds markup: %q", lang, m.Body)
		}
	}
	if b := Both("a@example.test", "moderation_x", "S", "en", "ar"); !strings.Contains(b.HTML, ">Maktaba</span>") {
		t.Errorf("Both: no wordmark")
	}
}
