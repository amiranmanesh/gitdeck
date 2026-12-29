# GitDeck

<p align="center"><img src="docs/screenshots/graph-1440.png" alt="GitDeck" width="900"></p>

GitDeck یک Git control center برای macOS است. یک یا چند پوشه را که چند repository داخلش دارند اضافه می‌کنید و همه را یک‌جا می‌بینید: Graph تاریخچه شبیه Git Graph، تغییرات commit‌نشده با diff، branchها و کارهای روزمره‌ی Git. یک daemon کوچک (Go) خود UI را سرو می‌کند، پس حتی وقتی اپ بسته است هم از هر browser قابل استفاده است.

[English README](README.md)

## امکانات

- چند repo در یک پنجره: hide، ترتیب، fold و label رنگی برای هر repo؛ با `Cmd+K` سریع بین repoها جابه‌جا می‌شوید.
- Graph تاریخچه با lane، merge، برچسب branch و tag و ردیف «Uncommitted changes».
- Changes: stage برای هر فایل یا هر block، commit، amend، stash.
- Branch: ساخت، checkout، merge، rebase، tag، fetch، pull و push.
- تب Files: repository را مثل یک file manager روی HEAD، یک branch، tag یا هر commit مرور کنید و فایل را با شماره‌ی خط و syntax highlight ببینید.
- Layout دلخواه: جداکننده‌ی بین Graph و Details را بکشید تا اندازه‌اش عوض شود، یا Details را ببندید تا Graph تمام عرض را بگیرد. GitDeck هر دو را یادش می‌ماند.
- Syntax highlight در diff برای حدود ۳۰ زبان.
- اکانت GitHub، GitLab یا سرور self-hosted (اختیاری): اتصال با access token یا همان login در `gh` و `glab`. بعد از اتصال، repository را از یک فهرست clone می‌کنید و fetch، pull و push روی HTTPS دیگر رمز نمی‌پرسد.
- دستیار AI (اختیاری): نوشتن commit message و review تغییرات با ابزاری که خودتان دارید: Claude Code، Codex، Antigravity (مدل‌های Gemini با اکانت Google)، GitHub Copilot، OpenCode یا هر ابزار دیگری که ACP را پشتیبانی کند. API key لازم نیست و فایل‌های حساس هرگز فرستاده نمی‌شوند؛ مقدارهای محرمانه داخل متن هم پنهان می‌شوند. اگر بخشی از تغییر خوانده نشده باشد، کنار سطح ریسک عبارت partial view می‌آید. review قوانین پروژه را هم می‌خواند، خطی را که نقل می‌کند بررسی می‌کند و نشان می‌دهد مدل چه چیزی دیده است. فایل `.gitdeck/review.md` را می‌توان داخل اپ دید، ویرایش کرد یا از روی کد ساخت ([توضیح کامل](docs/review-context.md)).
- سبک: بدون Electron. daemon به‌تنهایی حدود ۱۱ تا ۲۰ مگابایت RAM می‌خواهد و اپ همراه با پردازه‌های WebKit حدود ۱۰۱ مگابایت.
- UI از موبایل ۳۶۰ پیکسل تا دسکتاپ بزرگ responsive است.

## نصب

1. از صفحه‌ی [Releases](https://github.com/amiranmanesh/gitdeck/releases/latest) فایل `GitDeck-<version>-macos-universal.zip` را بگیرید (Apple silicon و Intel) و `GitDeck.app` را در `/Applications` بگذارید.
2. اپ با Apple Developer ID امضا نشده و notarize هم نشده است، پس Gatekeeper بار اول جلویش را می‌گیرد. یکی از این دو راه:
   - روی `GitDeck.app` راست‌کلیک کنید، **Open** و دوباره **Open** (فقط یک بار).
   - یا در Terminal: `xattr -dr com.apple.quarantine /Applications/GitDeck.app`
3. برای ساخت از سورس: `make build` و بعد `open build.noindex/GitDeck.app`.

## اجرا

- اپ: `GitDeck.app` را باز کنید. `Cmd+O` یک پوشه اضافه می‌کند.
- پنل وب: آدرس `http://127.0.0.1:47823`. بدون اپ: `build.noindex/gitdeckd serve`.
- همیشه روشن: `make install` (LaunchAgent)، و `make uninstall` برای حذف.

## اتصال اکانت و AI

- **Settings** را باز کنید (چرخ‌دنده در sidebar یا `Cmd+,`). برای سرور خودتان **GitLab or self-hosted** را بزنید و آدرسش را وارد کنید. لینک داخل پنجره صفحه‌ی ساخت token را با نام و scopeهای آماده باز می‌کند؛ token را بسازید، paste کنید و **Connect** را بزنید.
- token در keychain مک ذخیره می‌شود، نه در فایل تنظیمات.
- برای اکانت شخصی Gemini، در تب **AI** گزینه‌ی **Antigravity** را اضافه کنید.

## تنظیمات و امنیت

- فایل تنظیمات: `~/Library/Application Support/gitdeck/config.json`.
- پیش‌فرض فقط روی `127.0.0.1` گوش می‌دهد. برای دسترسی از شبکه‌ی محلی، `"bind": "0.0.0.0"` را بگذارید؛ آن‌وقت ورود با token اجباری است (`gitdeckd token`). TLS ندارد، پس فقط روی شبکه‌ی قابل‌اعتماد یا پشت tunnel استفاده کنید.
- token مثل password است؛ هر کس آن را داشته باشد روی repoهای شما عملیات Git انجام می‌دهد.

## توسعه

`make dev`، `make test-go`، `make test-e2e`، `make ci` و `make dist` در README انگلیسی توضیح داده شده‌اند.

## مجوز

[MIT](LICENSE)
