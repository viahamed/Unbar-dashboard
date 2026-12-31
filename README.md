# Unbar Dashboard

**[فارسی](#فارسی) | [English](#english-summary)**

<a id="فارسی"></a>

<div dir="rtl" lang="fa">

داشبورد سبک و امن آنبار برای سرور لینوکس. روی سرور ایران نصب می‌شود، از راه تونل DNS به سرور آنبار وصل می‌شود و فقط یک خروجی **SOCKS5 محلی** می‌دهد تا در همان سرور به‌عنوان Outbound در 3x-ui یا هر برنامهٔ دیگری استفاده شود.

TUN، Kill switch و پراکسی شبکهٔ محلی ندارد؛ عمداً ساده، سبک و تک‌کاره است. یک فایل اجرایی، بدون وابستگی، با سرویس systemd.

> نسخهٔ فعلی: **1.0.4** — معماری‌ها: x86_64 و ARM64 — نیاز: لینوکس با systemd و دسترسی root.

## امکانات

### داشبورد

- فارسی (راست‌به‌چپ، وزیرمتن) و انگلیسی (Inter)، با کلید FA/EN بالای پنل و در صفحهٔ ورود.
- حالت روشن و تیره و شخصی‌سازی رنگ اصلی و تأکیدی؛ روی همان دستگاه ذخیره می‌شود.
- روی موبایل و دسکتاپ مرتب است و با دامنه و HTTPS به‌صورت وب‌اپ قابل نصب است.
- بخش‌ها: **خانه، ریزالورها، سرورها، تنظیمات، لاگ‌ها و راهنما**.

### خانه

- وضعیت اتصال و سرور فعال، کشور و آی‌پی سرور، مدت اتصال و آمار لحظه‌ای دانلود، آپلود، تأخیر، کیفیت اتصال، ریزالورهای فعال، جریان‌ها و مصرف امروز، جلسه و ماه.
- نمودار حبابی ریزالورها با محورهای قابل شخصی‌سازی بر اساس همهٔ مقادیر جدول: رتبه، کیفیت، تأخیر مؤثر (RTT)، گم‌شدن (Loss)، پاسخ DNS، دادهٔ حمل‌شده، سهم داده و نمونه. کشیدن، زوم، باریک و عریض‌کردن هر محور، Fit و Reset دارد. محور پاسخ DNS از 512 تا 1232 و کیفیت از 0 تا 100٪ است و حباب‌ها همیشه داخل قاب می‌مانند.
- جدول ریزالورها با مرتب‌سازی همهٔ ستون‌ها و مقدار دقیق لحظه‌ای.
- نمایش ساکس محلی همراه نام کاربری و رمز، با کلید چشم برای دیدن رمز.
- دکمه‌های اتصال، قطع و راه‌اندازی مجدد سرویس. قطع دستی خودکار دوباره وصل نمی‌شود.

### ریزالورها

- چهار منبع مثل اندروید: **داخلی (Built-in)، سفارشی (Custom)، وارد کردن فایل (Import)** از گوشی یا کامپیوتر و **DNS شبکه (Network)**.
- اسکن گرافیکی سه‌مرحله‌ای با شمارش آزموده‌شده، تأییدشده و ذخیره‌شده؛ ۲۴ ریزالور برتر هر منبع جدا ذخیره می‌شود.
- تغییر منبع، وارد کردن فایل یا ذخیرهٔ فهرست سفارشی، سرویس را خودکار راه‌اندازی مجدد می‌کند.
- حالت انتقال **UDP** یا **UDP + TCP** و سوییچ **IPv6** در همین بخش است و همان لحظه ذخیره می‌شود.

### سرورها

- افزودن سرور با لینک `unbar://`، JSON یا دستی؛ تست تأخیر هر سرور.
- اشتراک (Subscription) داخل کارت کشویی: افزودن، به‌روزرسانی، ویرایش و حذف لینک‌ها، بدون کارت جدا برای هر لینک. قالب‌های JSON و لینک پشتیبانی می‌شوند.
- سوییچ‌های **سریع‌ترین سرور (Fastest)** و **تعویض خودکار (Auto switch)** در همین بخش‌اند.

### تنظیمات

- پورت ساکس محلی، نام کاربری و رمز ساکس (هر دو خالی یعنی بدون رمز)، پورت داشبورد، دامنهٔ HTTPS و تغییر رمز داشبورد.
- اتصال خودکار هنگام شروع، پشتیبان‌گیری و بازیابی تنظیمات و سرورها.
- ری‌استارت هوشمند (پیش‌فرض روشن): اگر میانگین و میانهٔ کیفیت ریزالورهای سالم هر دو ۳ دقیقه پیاپی زیر ۵۰٪ بمانند، سرویس راه‌اندازی مجدد می‌شود؛ حداکثر ۳ تلاش با انتظار ۱۰ و ۲۰ دقیقه، بعد سکوت ۱، ۲ و ۴ ساعته و سقف ۶ ری‌استارت در ۲۴ ساعت. وضعیتش در خانه دیده می‌شود و از تنظیمات خاموش می‌شود.
- لاگ‌ها در بخش جدا، با کپی و دانلود فایل txt روی گوشی یا کامپیوتر.
- راهنمای کامل فارسی و انگلیسی داخل داشبورد، ساده و مرتب.

### امنیت

- داشبورد رمز دارد؛ رمز با PBKDF2-SHA256 و ۲۱۰٬۰۰۰ دور ذخیره می‌شود، نه متن ساده.
- نشست‌ها هش‌شده و با دسترسی 0600 ذخیره می‌شوند، از ری‌استارت جان سالم به در می‌برند و انقضای ۳۰روزهٔ لغزان دارند. تغییر رمز، نشست‌های دیگر را بیرون می‌اندازد.
- محدودیت تلاش ورود، کوکی HttpOnly و SameSite=Strict و در HTTPS کوکی Secure.
- ضد اسکن و انگشت‌نگاری: هدرهای امنیتی کامل (CSP، X-Frame-Options، Referrer-Policy، Permissions-Policy و در HTTPS هدر HSTS)، `X-Robots-Tag: noindex` و `robots.txt` بسته، پاسخ 404 عمومی یکسان برای همهٔ مسیرهای ناموجود، بدون لیست فایل و بدون نمایش نسخه پیش از ورود.
- ساکس فقط روی `127.0.0.1` است و از بیرون دیده نمی‌شود؛ فقط پورت داشبورد در فایروال باز می‌شود.
- سرویس با کاربر جدا و محدودیت‌های systemd اجرا می‌شود و هنگام بوت خودکار شروع و وصل می‌شود. اگر تونل قطع شود، خروجی ساکس بسته می‌ماند و ترافیک مستقیم از آی‌پی سرور بیرون نمی‌رود.

## نصب آنلاین (آخرین نسخه)

روی سرور لینوکس با دسترسی root:

```bash
curl -fsSL https://raw.githubusercontent.com/viahamed/Unbar-dashboard/main/packaging/install.sh | sudo bash
```

اسکریپت همیشه **آخرین نسخهٔ منتشرشده (latest)** را از GitHub می‌گیرد، هش SHA-256 را بررسی می‌کند، سرویس را می‌سازد و سلامت داشبورد را چک می‌کند. هنگام نصب این‌ها پرسیده می‌شود:

1. پورت داشبورد — پیش‌فرض `2087`.
2. پورت ساکس محلی — پیش‌فرض `1080`.
3. دامنه برای HTTPS — خالی یعنی آی‌پی و HTTP.
4. رمز داشبورد — حداقل ۸ حرف، دوبار.

نصب نسخهٔ مشخص:

```bash
curl -fsSL https://raw.githubusercontent.com/viahamed/Unbar-dashboard/main/packaging/install.sh | sudo UNBAR_VERSION=v1.0.4 bash
```

نصب بدون پرسش (خودکار):

```bash
curl -fsSL https://raw.githubusercontent.com/viahamed/Unbar-dashboard/main/packaging/install.sh -o install.sh
sudo UNBAR_DASHBOARD_PORT=2087 UNBAR_SOCKS_PORT=1080 UNBAR_DOMAIN=panel.example.com \
  UNBAR_DASHBOARD_PASSWORD='رمز-قوی-خودت' bash install.sh
```

## نصب آفلاین (گام‌به‌گام)

برای وقتی اینترنت سرور قطع است یا به GitHub دسترسی ندارد. فایل‌های آفلاین هم در پوشهٔ [`dist/`](dist/) همین ریپو هستند و هم در بخش Releases.

1. روی دستگاهی که اینترنت دارد، فایل معماری سرور را بگیر:
   - سرور x86_64: `unbar-dashboard-linux-amd64.tar.gz`
   - سرور ARM64: `unbar-dashboard-linux-arm64.tar.gz`
   - فایل `SHA256SUMS` را هم بگیر.
2. فایل‌ها را به سرور منتقل کن؛ مثلاً با SCP:

   ```bash
   scp unbar-dashboard-linux-amd64.tar.gz SHA256SUMS root@SERVER_IP:/root/
   ```

3. روی سرور، درستی فایل را بررسی کن:

   ```bash
   cd /root
   sha256sum -c SHA256SUMS
   ```

   باید جلوی فایل معماری سرور `OK` نوشته شود. اگر `FAILED` دیدی، فایل خراب منتقل شده؛ دوباره منتقلش کن.

   > فایل `SHA256SUMS` را از همان جایی بگیر که بسته را گرفته‌ای (پوشهٔ `dist/` یا Releases)؛ بسته‌های این دو جا جدا ساخته شده‌اند و هش‌هایشان یکی نیست.
4. فایل را باز کن و وارد پوشه شو:

   ```bash
   tar -xzf unbar-dashboard-linux-amd64.tar.gz
   cd unbar-dashboard-1.0.4-linux-amd64
   ```

5. نصب را اجرا کن:

   ```bash
   sudo ./install.sh
   ```

6. به پرسش‌ها پاسخ بده: پورت داشبورد، پورت ساکس، دامنهٔ اختیاری و رمز داشبورد.
7. پایان نصب، نشانی داشبورد و ساکس محلی چاپ می‌شود. داشبورد را در مرورگر باز کن و با رمز وارد شو.
8. در داشبورد، بخش **سرورها**، سرور یا لینک اشتراک را اضافه کن، در بخش **ریزالورها** یک اسکن بگیر و بعد وصل شو.
9. در 3x-ui یک Outbound از نوع SOCKS بساز: نشانی `127.0.0.1` و پورت ساکس انتخابی. اگر برای ساکس نام کاربری و رمز گذاشته‌ای، همان‌ها را آنجا هم وارد کن.

> نصب آفلاین هیچ دانلودی ندارد؛ اسکریپت، باینری داخل همان بسته را نصب می‌کند.

## ارتقا

همان دستور نصب آنلاین را دوباره اجرا کن. تنظیمات، سرورها، اشتراک و رمز حفظ می‌شوند و چیزی پرسیده نمی‌شود. اگر داشبورد بعد از ارتقا بالا نیاید، اسکریپت خودکار به نسخهٔ قبلی برمی‌گردد.

نصب قبلی با نام `unbar-linux` هم خودکار به `unbar-dashboard` مهاجرت می‌کند و تنظیمات و سرورهایش حفظ می‌شود.

## دامنه و HTTPS

- بدون دامنه: `http://SERVER_IP:2087` — رمز در مسیر رمزنگاری نمی‌شود؛ فقط برای شروع و تست.
- با دامنه: `https://panel.example.com:2087` — گواهی Let's Encrypt خودکار گرفته می‌شود.
- اعتبارسنجی گواهی فقط از پورت عمومی 80 یا 443 انجام می‌شود و خود داشبورد روی پورت سفارشی می‌ماند. اگر هر دو پورت بسته یا درگیر برنامهٔ دیگری باشند، یکی را به این سرور برسان یا از آی‌پی و HTTP استفاده کن.
- رکورد DNS دامنه باید به آی‌پی همین سرور اشاره کند.

## مدیریت سرویس

```bash
systemctl status unbar-dashboard      # وضعیت
systemctl restart unbar-dashboard     # راه‌اندازی مجدد
journalctl -u unbar-dashboard -f      # لاگ زنده
unbar-dashboard version               # نسخه
```

مسیرها: تنظیمات `/etc/unbar-dashboard/config.json` (دسترسی 0600)، داده و لاگ `/var/lib/unbar-dashboard`، باینری `/usr/local/bin/unbar-dashboard`.

## حذف

```bash
sudo ./uninstall.sh            # حذف برنامه، نگه‌داشتن تنظیمات
sudo ./uninstall.sh --purge    # حذف کامل با تنظیمات و داده
```

## ساخت از سورس

نیاز: Go 1.26 یا جدیدتر.

```bash
git clone https://github.com/viahamed/Unbar-dashboard.git
cd Unbar-dashboard/core
go vet ./...
go test ./...
cd ..
./scripts/build-release.sh 1.0.4   # بسته‌های آفلاین در dist/
```

</div>

## English summary

Unbar Dashboard is a light, secure Linux client for an Iran server: it connects to an Unbar server through a DNS tunnel and exposes only a local SOCKS5 output on `127.0.0.1`, ready to use as an outbound in 3x-ui. No TUN, no kill switch, no LAN proxy — one static binary with a hardened systemd service.

The bilingual (FA/EN) dashboard offers live stats, a customizable resolver bubble chart and sortable table, four resolver sources (Built-in, Custom, Import, Network) with graphical scanning, servers and subscriptions, Fastest and Auto switch, smart restart (on by default: restarts the service when mean and median healthy-resolver quality both stay below 50% for 3 minutes, at most 3 attempts with 10- and 20-minute waits, then 1/2/4-hour silence and a cap of 6 restarts per 24 hours), UDP / UDP+TCP transport, IPv6, personalization (theme and colours), separate logs with copy and txt download, backup/restore and a full in-app guide. Security includes a PBKDF2-hashed dashboard password, hashed persistent sessions, login rate limiting, strict cookies, full security headers, noindex and generic 404 responses against scanning and fingerprinting.

Install online (always the latest release, SHA-256 verified):

```bash
curl -fsSL https://raw.githubusercontent.com/viahamed/Unbar-dashboard/main/packaging/install.sh | sudo bash
```

Offline: download `unbar-dashboard-linux-amd64.tar.gz` (or `-arm64`) and `SHA256SUMS` from Releases or [`dist/`](dist/), copy them to the server, verify with `sha256sum -c SHA256SUMS`, extract, and run `sudo ./install.sh`. Take `SHA256SUMS` from the same place as the tarball (`dist/` or Releases): the two are built separately and their hashes differ. Re-running the installer upgrades in place and keeps all settings.

Related repositories: [Android app](https://github.com/viahamed/unbar), [iOS app](https://github.com/viahamed/unbar-ios), [Windows app](https://github.com/viahamed/unbar-windows), [server setup](https://github.com/viahamed/unbar-server). Changes: [CHANGELOG.md](CHANGELOG.md). Contributing: [CONTRIBUTING.md](CONTRIBUTING.md). Security reports: [SECURITY.md](SECURITY.md).

## License / مجوز

[GPL-3.0](LICENSE) — by Break The Barriers. Built on the [Soar](third_party/soar) DNS tunnel; third-party notices in [`third_party/NOTICES.md`](third_party/NOTICES.md).

<div dir="rtl" lang="fa">

[GPL-3.0](LICENSE) — ساختهٔ Break The Barriers. بر پایهٔ تونل DNS پروژهٔ [Soar](third_party/soar)؛ اطلاعیه‌های شخص ثالث در [`third_party/NOTICES.md`](third_party/NOTICES.md).

نگه‌دارنده: **viahamed** ([github.com/viahamed](https://github.com/viahamed)).

</div>

Maintainer: **viahamed** ([github.com/viahamed](https://github.com/viahamed)).
