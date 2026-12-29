# SoosisVpn --- سند جامع مسیر، نیازمندی‌ها و برنامه اجرای پروژه

**نسخه:** 1.0\
**تاریخ:** ۲۸ دسامبر ۲۰۲۶\
**پروژه مادر:** H2MP (Hysteria 2 Management Platform)\
**نام ربات تلگرام:** `SoosisVpn`\
**وضعیت سند:** مبنای توافق‌شده برای تحلیل، طراحی و پیاده‌سازی؛ هنوز مجوز
شروع کدنویسی صادر نشده است.

> **Phase 0.1 — Owner-approved decisions update:** This document has been
> updated with the owner-approved Phase 0.1 decisions. The detailed design
> is in `docs/soosisvpn/`. If any older section conflicts with the
> "Phase 0.1 — Owner Approved Decisions and Updates" section at the end of
> this document, that section and the Phase 0.1 design documents prevail;
> no prior requirement has been removed, and only conflicting/ambiguous
> items were updated or documented. The following applies throughout:
>
> - **Confirmed requirements:** loyalty 10%, referral 10%, representative 30%;
>   calculation on actual paid amount after discounts, rounded down (floor)
>   to whole toman; wallet top-ups and free gifts earn no rewards/commissions;
>   financial calculation once per eligible order settlement, including split
>   payments; real gift-subscription deletion after volume exhaustion without
>   deleting the H2MP User and while keeping the Claim permanently; permanent
>   unique product identity and claimability of a recreated product; negative
>   wallet balance/debt allowed on refunds and debt settled from future
>   credits; multiple independent subscriptions per H2MP User; exact outputs
>   Mihomo complete, Xray normal, sing-box full and QR; atomic volume/time
>   add-ons preserving the link; notification timings; independent Telegram
>   admins managed from the web panel; Unix Socket with Peer Credentials; no
>   receipt image stored in H2MP; bot token in Secret Store validated by
>   `getMe`; initial version single-tenant with future-ready design; separate
>   Commerce Notification Outbox and no claim of exactly-once Telegram
>   delivery.
> - **Owner-approved final refinements:** v1 full-order refunds only and
>   partial refunds deferred; payment approval above remaining order amount
>   rejected; overpayments require explicit admin review/resolution and are
>   never auto-credited to wallets or used to generate rewards/commissions;
>   no discount/coupon feature in v1 (keep order discount fields, discount
>   amount remains zero, financial base remains actual paid after discounts);
>   one configured private Telegram group shared by all bot admins for
>   receipts; all replacement receipt records/metadata preserved, new
>   submissions never overwrite previous records; one final approval/rejection
>   decision per payment enforced concurrency-safely server-side; customer
>   notifications use H2MP authoritative `Used + Reserved` quota evaluation,
>   UTC scheduling, dedupe reset for new quota periods/quota top-ups/expiration
>   renewals, and stop for deleted/revoked subscriptions; support stores text
>   and metadata and uses Telegram File IDs without permanent H2MP file
>   storage, never guarantees Telegram availability, and allows resending
>   unavailable attachments; all registered Telegram admins initially have
>   equal management permissions (no granular roles in v1), refunds and
>   representative withdrawals require explicit second confirmation before
>   finalization, token/admin-list management remains in the H2MP web panel,
>   and authorization is server-side/audited; Telegram unavailability never
>   prevents H2MP core installation, H2MP may be installed without activating
>   the bot, an unvalidated token is never marked valid, provisioning is
>   retryable, and validation/activation/token replacement are available via
>   the H2MP web panel.
> - **Technical design decisions:** data/accounting/multiple-subscription
>   design, internal API contract, service/install/backup architecture,
>   threat model and roadmap are in `docs/soosisvpn/`.
> - **Deferred decisions:** previous open business policies were resolved by
>   the owner in the final Phase 0.1 review (full/partial refunds and
>   overpayments, discounts/coupons, receipts/admin group, notification
>   boundaries, support attachments, admin permissions/second confirmation,
>   installation without Telegram access). Remaining items are mainly
>   technical verification and pricing details for volume/time add-on
>   packages and the future gateway; they are recorded in
>   `docs/soosisvpn/08-open-issues-and-risks.md` and
>   `docs/soosisvpn/09-owner-decisions-and-phase0.1-closure.md`.
> - **Items requiring implementation-time verification:** cross-version
>   Authd/Agent compatibility, legacy user migration mapping, Snapshot size
>   bounds, real Telegram behavior (including File IDs and receipt messages),
>   and convergence of Agent/Authd/Core external effects with outbox and
>   reconciliation; detailed in those documents and the roadmap.
> - **Atomicity boundary (Phase 0.1):** a database transaction is atomic
>   only for H2MP database state. Agent/Authd/Core/Telegram external effects
>   are not atomic with the DB transaction and must be coordinated through a
>   transactional outbox, recoverable operation state, reconciliation and
>   compensating actions where appropriate.

------------------------------------------------------------------------

## 1. هدف پروژه

طراحی و اضافه‌کردن یک زیرسیستم فروش و مدیریت اشتراک Hysteria 2 به H2MP که
رابط اصلی مشتریان آن ربات تلگرام **SoosisVpn** باشد.

ربات باید روی همان VPS میزبان H2MP اجرا شود و نصب، پیکربندی، راه‌اندازی،
ارتقا، پایش، توقف و بازیابی آن از طریق Installer و سازوکارهای عملیاتی
خود H2MP مدیریت شود.

این پروژه صرفاً یک ربات ساده فروش نیست؛ یک فروشگاه تلگرامی یکپارچه با
H2MP است که محصولات، سفارش‌ها، پرداخت‌ها، اشتراک‌ها، کیف پول مشتری، دعوت
دوستان، نمایندگی و پشتیبانی را مدیریت می‌کند.

**اصل بنیادین:** H2MP مرجع اصلی مدیریت کاربران سرویس، اشتراک‌ها، مصرف،
محدودیت اتصال، تولید کانفیگ و Subscription باقی می‌ماند. SoosisVpn نباید
یک سامانه موازی برای مدیریت Core یا اشتراک‌های Hysteria بسازد.

## 2. اصول غیرقابل‌چشم‌پوشی

1.  پیش از هر تغییر، معماری و قابلیت‌های موجود H2MP بررسی شوند.
2.  قابلیت موجود دوباره پیاده‌سازی نشود؛ به‌خصوص مدیریت اشتراک، محدودیت
    اتصال، حجم، زمان و Subscription.
3.  ارتباط ربات با H2MP از APIها و سرویس‌های داخلی امن و پشتیبانی‌شده
    انجام شود؛ دسترسی مستقیم و پراکنده به دیتابیس یا دست‌کاری فایل‌های
    Core ممنوع است.
4.  اطلاعات فروشگاهی جدید در ساختار داده H2MP و مطابق الگوهای فعلی آن
    نگهداری شوند؛ دیتابیس موازی برای کاربران و اشتراک‌های Hysteria ساخته
    نشود.
5.  نصب ربات بخشی از Installer رسمی H2MP باشد، نه یک راهنمای نصب دستی
    جداگانه.
6.  خطا یا توقف ربات نباید پنل وب، Control Plane، Agentها یا سرویس
    Hysteria را از دسترس خارج کند.
7.  همه عملیات مالی و تغییرات حساس باید در برابر اجرای تکراری، هم‌زمانی و
    خطا مقاوم باشند.
8.  هیچ قابلیت یا مرحله‌ای بدون تست و شواهد واقعی PASS اعلام نشود.
    وضعیت‌ها باید به PASS، FAIL، NOT VERIFIED یا BLOCKED تفکیک شوند.
9.  تغییرات محدود به محدوده موردنیاز باشند؛ از refactor نامرتبط، حذف
    فایل‌ها، بازنویسی تنظیمات کاربر و عملیات مخرب Git خودداری شود.
10. طراحی رابط و پیام‌های مشتری فقط فارسی و راست‌چین باشد.

## 3. هویت و تجربه بصری SoosisVpn

نام دقیق ربات: **SoosisVpn**

شخصیت و ظاهر: - بامزه، دوست‌داشتنی، گیرا و به‌یادماندنی. - ظاهر حرفه‌ای و
منظم؛ بامزگی نباید خوانایی یا اعتماد در پرداخت را کاهش دهد. - استفاده از
شخصیت بصری سوسیس کارتونی به‌عنوان المان هویتی، هماهنگ با هویت بصری
برند. - پیام‌ها کوتاه، خوش‌لحن، فارسی و قابل‌فهم باشند. - دکمه‌ها نام‌های
روشن و یکدست داشته باشند. - در مراحل حساس مانند پرداخت، تأیید رسید،
برداشت و انقضا، متن‌ها دقیق و بدون شوخی مبهم باشند. - تمام رابط مشتری
فارسی و RTL باشد. - متن‌های قابل‌تغییر مانند پیام خوشامد، راهنما، پشتیبانی
و اعلان‌ها از تنظیمات قابل مدیریت باشند.

منوی اصلی پیشنهادی: - خرید اشتراک - اشتراک‌های من - اشتراک هدیه - کیف
پول - دعوت دوستان - پشتیبانی - درخواست نمایندگی - راهنما

پس از تأیید درخواست نمایندگی، بخش مستقل «پنل نمایندگی» و «کیف پول
نماینده» به منوی کاربر اضافه شود.

## 4. معماری و یکپارچگی با H2MP

اجزای منطقی: - Telegram Bot Adapter: دریافت و پاسخ به پیام‌ها و
Callbackهای تلگرام. - Bot Application Services: منطق جریان‌های فروش و
تعاملات ربات. - H2MP Integration Layer: ارتباط امن با APIها و سرویس‌های
داخلی H2MP. - Commerce Domain: محصولات، سفارش‌ها، پرداخت‌ها، هدایا و
قوانین فروش. - Wallet and Ledger Domain: اعتبار مشتری، پاداش‌ها، پورسانت
و برداشت. - Referral and Reseller Domain: انتساب دعوت و نمایندگی. -
Notification Worker: صف و ارسال اعلان‌ها. - Persistence: ذخیره اطلاعات
فروشگاهی در چارچوب دیتابیس و Migrationهای H2MP. - Installer/Operations
Integration: نصب، تنظیم، اجرا، ارتقا، سلامت و بازیابی.

مرزبندی داده: - هویت و وضعیت سرویس Hysteria، اشتراک، حجم مصرف‌شده،
محدودیت اتصال، زمان و تولید کانفیگ باید از H2MP/Core خوانده و توسط
سرویس‌های رسمی H2MP تغییر داده شوند. - اطلاعات اختصاصی تجارت الکترونیکی
مانند محصول، سفارش، رسید، پرداخت، کیف پول، پاداش، دعوت، نمایندگی، برداشت
و تنظیمات ربات در مدل داده فروشگاهی H2MP ذخیره شوند. - Telegram ID باید
به‌عنوان شناسه خارجی کاربر ثبت شود؛ ایجاد هویت تکراری برای یک Telegram ID
ممنوع است. - مدل داده دقیق و تعداد جدول‌ها پس از بررسی Schema موجود تعیین
شود؛ فهرست مفهومی این سند الزام به ساخت جدول‌های یک‌به‌یک نیست. 

## 5. حساب کاربری مشتری

-   کاربر با `/start` بدون تأیید ادمین وارد ربات شود.
-   Telegram ID مبنای شناسایی حساب تلگرامی باشد.
-   پروفایل کاربر و ارتباط آن با کاربران/اشتراک‌های H2MP به‌صورت امن
    نگهداری شود.
-   کاربر بتواند محصولات، سفارش‌ها و اشتراک‌های خود را مشاهده کند.
-   حساب‌های تکراری برای یک Telegram ID ایجاد نشوند.
-   در صورت مسدودسازی کاربر توسط ادمین، سیاست دسترسی او به خرید و
    امکانات مشخص و اعمال شود.

## 6. سیستم محصولات و پلن‌ها

ادمین از داخل ربات بتواند محصول تعریف و مدیریت کند.

فیلدهای مفهومی هر محصول: - نام - توضیحات - مدت اعتبار - محدودیت حجمی:
مقدار مشخص یا نامحدود - محدودیت اتصال هم‌زمان - قیمت به تومان - نوع: پولی
یا هدیه - وضعیت فعال/غیرفعال - ظرفیت کل فروش، در صورت تعیین سقف -
تنظیمات مربوط به نمایش و ترتیب

محصولات پولی: - در فهرست خرید نمایش داده شوند. - برای دریافت، سفارش و
پرداخت موفق لازم باشد.

محصولات هدیه: - در دکمه و بخش مستقل «اشتراک هدیه» نمایش داده شوند. -
رایگان باشند و پرداخت نخواهند. - در این نسخه هدایا **محدودیت حجمی**
دارند. - هر کاربر هر محصول هدیه را فقط یک بار دریافت کند. - دریافت هدیه
بدون تأیید ادمین انجام شود. - پس از تمام‌شدن حجم، کانفیگ دیگر کار نکند و
اشتراک هدیه در H2MP حذف شود. - با وجود حذف اشتراک از H2MP، شناسه کاربر و
سابقه دریافت آن هدیه در داده فروشگاهی باقی بماند تا کاربر نتواند دوباره
همان هدیه را دریافت کند. - حذف اشتراک هدیه نباید سابقه Claim را حذف
کند. - ادمین بتواند محصول هدیه را فعال/غیرفعال و مشخصات آن را مدیریت
کند. 

رفتار محصول در برابر تغییرات: - تغییر قیمت یا مشخصات محصول نباید
سفارش‌های قبلی را عطف‌به‌ماسبق تغییر دهد. - اطلاعات مهم محصول در زمان ثبت
سفارش به‌صورت Snapshot در سفارش ذخیره شود. - حذف/غیرفعال‌سازی محصول نباید
سوابق خرید و دریافت هدیه را از بین ببرد.

## 7. خرید اشتراک

جریان خرید: 1. کاربر محصول فعال را انتخاب کند. 2. جزئیات و قیمت را
ببیند. 3. اگر اشتراک فعال دارد، یکی از این دو روش را انتخاب کند: - تمدید
همان اشتراک و حفظ لینک فعلی. - ایجاد اشتراک مستقل و دریافت لینک جدید. 4.
روش پرداخت را انتخاب کند. 5. پرداخت انجام یا رسید ارسال شود. 6. پس از
تأیید قطعی پرداخت، عملیات اشتراک در H2MP اجرا شود. 7. لینک Subscription،
کانفیگ مستقیم Hysteria 2 و QR Code به کاربر تحویل داده شود.

اشتراک جدید و تمدید باید از مسیرهای رسمی H2MP انجام شوند. سفارش موفق
نباید باعث ایجاد چند اشتراک در اثر Retry یا Callback تکراری شود.



## 8. پرداخت‌ها

### 8.1 درگاه اینترنتی --- موقتاً غیرفعال

-   قابلیت درگاه پرداخت اینترنتی در طراحی و معماری آینده‌نگرانه پیش‌بینی
    شود، اما در نسخه فعلی کاملاً غیرفعال باشد.
-   هیچ درگاه واقعی متصل یا قابل‌استفاده برای مشتری نباشد.
-   گزینه درگاه در منوی پرداخت نمایش داده نشود، یا در صورت نیاز مدیریتی
    با برچسب «فعلاً غیرفعال» مشخص شود؛ کاربر نباید بتواند پرداخت را از آن
    مسیر آغاز کند.
-   ساختار Integration به‌گونه‌ای باشد که پس از انتخاب ارائه‌دهنده در آینده
    بتوان آن را تکمیل کرد.
-   انتخاب ارائه‌دهنده و بررسی Callback، تطبیق مبلغ، شناسه تراکنش و کنترل
    پرداخت تکراری به مرحله بعد موکول است.
-   غیرفعال‌بودن درگاه نباید خرید با کیف پول یا کارت‌به‌کارت را مختل کند.

### 8.2 کارت‌به‌کارت با تأیید دستی

1.  کاربر سفارش یا شارژ کیف پول را ایجاد کند.
2.  مبلغ و شماره کارت مقصد نمایش داده شود.
3.  کاربر تصویر رسید را ارسال کند.
4.  رسید به سفارش/درخواست مشخص متصل و در وضعیت انتظار بررسی ثبت شود.
5.  ادمین رسید و جزئیات را مشاهده کند.
6.  ادمین تأیید یا رد کند.
7.  فقط پس از تأیید ادمین، پرداخت موفق تلقی و عملیات مالی/تحویل اجرا
    شود.
8.  در رد رسید، سفارش فعال نشود و علت رد به کاربر اطلاع داده شود.

ادمین بتواند شماره کارت مقصد و اطلاعات پرداخت کارت‌به‌کارت را از تنظیمات
مدیریت کند.



## 9. کیف پول مشتری

هر مشتری یک کیف پول عادی مستقل داشته باشد.

قابلیت‌ها: - مشاهده موجودی - شارژ با کارت‌به‌کارت - پرداخت سفارش با موجودی
کیف پول - پرداخت خرید حجم/زمان اضافه با کیف پول - دریافت پاداش وفاداری -
مشاهده پیام واریز اعتبار - اصلاح دستی موجودی توسط ادمین مجاز

تمام تغییرات موجودی باید به شکل عملیات مالی قابل ردیابی و با شناسه یکتا
ثبت شوند؛ حتی اگر رابط کاربر تاریخچه مالی پیشرفته نداشته باشد.

### پاداش وفاداری مشتری

-   

**شارژ کیف پول نباید خودش پاداش ۱۰٪ ایجاد کند.** پاداش برای خرید نهایی
کالا/خدمت محاسبه شود، نه انتقال پول به کیف پول؛ این مانع چرخه پاداش‌سازی
می‌شود.

### پرداخت سفارش با کیف پول

کاربر می‌تواند از موجودی کیف پول برای پرداخت استفاده کند. اگر پرداخت کیف
پول موفق و نهایی باشد: - سفارش پرداخت‌شده محسوب شود. - پورسانت نماینده،
در صورت تعلق، محاسبه شود. - پاداش دعوت، در صورت تعلق، محاسبه شود. -
پاداش وفاداری مشتری طبق قانون ۱۰٪ محاسبه شود. - عملیات باید اتمیک و
ضدتکرار باشد.

در این سند، پرداخت موفق کیف پول نیز پرداخت موفق است و صرفاً به‌دلیل
استفاده از کیف پول از پورسانت محروم نمی‌شود.

## 10. تمدید، افزایش حجم و افزایش زمان

برای اشتراک حجمی: - مشتری بتواند بسته حجم اضافه بخرد. - حجم به همان
اشتراک موجود اضافه شود. - لینک قبلی حفظ شود.

برای اشتراک نامحدود: - مشتری بتواند بسته زمان اضافه بخرد. - زمان به همان
اشتراک موجود اضافه شود. - لینک قبلی حفظ شود.

برای هر دو: - امکان دریافت/تولید لینک جدید نیز از طریق قابلیت
پشتیبانی‌شده H2MP وجود داشته باشد. - قیمت و مشخصات بسته‌های افزایش حجم و
زمان توسط ادمین مدیریت شود. - خریدهای اضافه، سفارش مستقل و پرداخت
قابل‌ردیابی داشته باشند. - پاداش وفاداری و پورسانت‌ها طبق قواعد پرداخت
موفق اعمال شوند.

اشتراک منقضی: - پس از پایان اعتبار، H2MP آن را غیرفعال کند. - کاربر
بتواند آن را مجدداً فعال/تمدید کند. - فعال‌سازی مجدد از مسیر رسمی H2MP
باشد و هویت اشتراک حفظ شود، مگر آنکه کاربر صریحاً اشتراک جدید انتخاب کند.



## 11. سیستم دعوت دوستان

-   هر کاربر یک لینک دعوت اختصاصی داشته باشد.
-   فقط لینک دعوت استفاده شود؛ کد معرف دستی وجود ندارد.
-   اولین انتساب معتبر دائمی باشد.
-   کاربر دعوت‌شده برای همیشه به دعوت‌کننده اولیه متصل بماند.
-   

## 12. سیستم نمایندگی فروش

### درخواست نمایندگی

-   هر کاربر بتواند از ربات درخواست نمایندگی بدهد.
-   درخواست برای ادمین نمایش داده شود.
-   ادمین درخواست را تأیید یا رد کند.
-   فقط پس از تأیید، قابلیت‌های نمایندگی فعال شوند.

### انتساب مشتری به نماینده

-   نماینده لینک اختصاصی داشته باشد.
-   مشتری جذب‌شده از طریق لینک به همان نماینده منتسب شود.
-   انتساب دائمی باشد و با لینک نماینده دیگر تغییر نکند.
-   اگر مشتری قبلاً به دعوت‌کننده یا نماینده‌ای منتسب شده باشد، انتساب جدید
    نباید آن را جابه‌جا کند.
-   قواعد تقدم و ثبت اولین انتساب باید در سرور enforce شوند، نه فقط در
    رابط ربات.

### پورسانت

-   

### کیف پول نماینده

-   نماینده یک کیف پول مستقل از کیف پول عادی مشتری دارد.
-   موجودی این دو کیف پول نباید با هم ادغام یا قابل‌انتقال باشد.
-   رابط ربات یک دکمه و بخش مستقل برای «کیف پول نماینده» داشته باشد.
-   موجودی قابل برداشت و درخواست‌های برداشت نمایش داده شوند.
-   پورسانت‌های موفق به کیف پول نماینده افزوده شوند.

### برداشت نماینده

نماینده با هر میزان موجودی بتواند درخواست برداشت ثبت کند؛ حداقل مبلغ
وجود ندارد.

اطلاعات لازم: - نام - نام خانوادگی - شماره کارت متعلق به خود نماینده -
مبلغ برداشت

فرآیند: 1. ثبت درخواست. 2. رزرو مبلغ درخواست‌شده از موجودی قابل برداشت.
3. نمایش اطلاعات درخواست برای ادمین. 4. واریز دستی توسط ادمین. 5. ثبت
تأیید پرداخت توسط ادمین. 6. اطلاع‌رسانی نتیجه به نماینده.

وضعیت‌ها: - در انتظار بررسی - در حال پرداخت - پرداخت‌شده - ردشده

در صورت رد درخواست، مبلغ رزروشده باید به موجودی قابل برداشت بازگردد.
درخواست تکراری نباید باعث برداشت چندباره از یک موجودی شود. شماره کارت و
اطلاعات هویتی باید محرمانه و فقط در اختیار ادمین‌های مجاز باشند.

## 13. قواعد تقدم پاداش‌ها و انتساب

برای هر پرداخت مشتری: - اگر مشتری به نماینده منتسب است: پورسانت ۳۰٪ به
نماینده تعلق می‌گیرد و پاداش دعوت ۱۰٪ به فرد دیگری تعلق نمی‌گیرد. - اگر
مشتری به نماینده منتسب نیست اما دعوت‌کننده عادی دارد: پاداش دعوت ۱۰٪ به
دعوت‌کننده تعلق می‌گیرد. - پاداش وفاداری ۱۰٪ خود مشتری، جدا از این دو
قاعده است. - اگر مشتری نه نماینده دارد و نه دعوت‌کننده، فقط پاداش وفاداری
خودش را می‌گیرد. - هیچ پاداشی نباید برای یک رویداد پرداخت بیش از یک بار
ثبت شود. - بازپرداخت باید پاداش‌ها و پورسانت‌های مرتبط را نیز طبق سیاست
مالی معکوس کند؛ اگر اعتبار خرج شده باشد، بدهی متناظر ثبت شود.



## 14. پشتیبانی مشتری

سیستم پشتیبانی ساده: - مشتری پیام متنی، تصویر یا فایل ارسال کند. - پیام
به ادمین برسد. - ادمین از طریق ربات پاسخ دهد. - پاسخ به همان مشتری
برگردد. - مکالمه قابل ادامه باشد. - مشتری اعلان پاسخ دریافت کند. - امکان
بستن مکالمه وجود داشته باشد.

سیستم تیکت پیشرفته، دسته‌بندی پیچیده یا تخصیص اپراتور لازم نیست.

## 15. اعلان‌ها

اعلان‌های خودکار: - ثبت سفارش - پرداخت موفق - رسید در انتظار بررسی -
تأیید یا رد رسید - فعال‌سازی اشتراک - نزدیک شدن به پایان اعتبار - نزدیک
شدن به اتمام حجم - اتمام حجم - پایان اعتبار - خرید موفق حجم یا زمان
اضافه - واریز پاداش وفاداری - واریز پاداش دعوت - واریز پورسانت نماینده -
تأیید یا رد درخواست نمایندگی - ثبت درخواست برداشت - تأیید، رد یا پرداخت
برداشت - پاسخ پشتیبانی

اطلاع‌رسانی قطعی یا اختلال سرویس به مشتریان به‌صورت دستی توسط ادمین انجام
می‌شود؛ سیستم خودکار تشخیص و ارسال پیام قطعی در محدوده فعلی نیست.



متن اعلان‌ها و پیام‌های اصلی از تنظیمات پنل وب قابل مدیریت باشند.

## 16. پنل مدیریت داخل ربات

ادمین‌های مجاز بتوانند: - محصولات را بسازند، ویرایش، حذف یا غیرفعال
کنند. - محصولات پولی و هدیه را مدیریت کنند. - سفارش‌ها را ببینند. - رسید
کارت‌به‌کارت را تأیید یا رد کنند. - کاربران را با Telegram ID جست‌وجو
کنند. - اطلاعات و اشتراک‌های کاربر را مشاهده کنند. - اشتراک را از طریق
عملیات مجاز H2MP فعال، غیرفعال، تمدید یا اصلاح کنند. - کیف پول عادی را
مشاهده و طبق مجوز اصلاح کنند. - درخواست‌های نمایندگی را بررسی کنند. -
نمایندگان را مشاهده و وضعیت آن‌ها را مدیریت کنند. - درخواست‌های برداشت را
بررسی و پرداخت دستی را تأیید کنند. - پیام‌های پشتیبانی را پاسخ دهند. -
تنظیمات فروش و اطلاعات کارت را مدیریت کنند. - پیام همگانی و اعلان دستی
اختلال را ارسال کنند. - متن‌های ربات و پیام‌ها را تنظیم کنند.

امکانات گزارش‌گیری مالی پیشرفته، خروجی Excel/CSV و داشبوردهای مدیریتی
حرفه‌ای در محدوده فعلی نیستند.

## 17. مدیریت ادمین‌ها در پنل وب H2MP

-   یک بخش اختصاصی در پنل وب H2MP برای مدیریت Telegram ID ادمین‌ها ایجاد
    شود.
-   افزودن و حذف شناسه عددی تلگرام.
-   فعال/غیرفعال کردن دسترسی ادمین.
-   دسترسی مدیریتی فقط برای افرادی باشد که در پنل وب مجاز شده‌اند.
-   ربات در هر عملیات حساس، مجوز را سمت سرور بررسی کند.
-   فهرست ادمین‌ها در یک منبع واحد نگهداری شود؛ فهرست مستقل و ناسازگار در
    ربات ایجاد نشود.
-   سیاست سطح دسترسی اولیه: ادمین‌های ثبت‌شده دسترسی مدیریتی یکسان داشته
    باشند، مگر اینکه بعداً نقش‌های متفاوت تصویب شوند.
-   

## 18. مدیریت کاربران از طریق ادمین

-   جست‌وجو با Telegram ID.
-   مشاهده پروفایل تلگرام و ارتباط با حساب H2MP.
-   مشاهده اشتراک‌ها و وضعیت آن‌ها.
-   مشاهده وضعیت سفارش‌ها.
-   مشاهده کیف پول عادی.
-   مسدودسازی یا رفع مسدودی دسترسی فروشگاهی.
-   اصلاح دستی اشتراک فقط از طریق سرویس‌های مجاز H2MP.
-   اصلاح موجودی با ثبت عملیات مالی مشخص و دلیل.

## 19. بازپرداخت

-   ادمین بتواند درخواست بازپرداخت را بررسی کند.
-   بازپرداخت تأیید یا رد شود.
-   وضعیت سفارش و پرداخت به‌روزرسانی شود.
-   اشتراک مرتبط، در صورت لزوم، از طریق H2MP غیرفعال شود.
-   پاداش وفاداری مربوط به پرداخت بازپرداخت‌شده کسر یا به‌عنوان بدهی ثبت
    شود.
-   پورسانت دعوت/نمایندگی مرتبط نیز طبق همان رویداد معکوس شود.
-   بازپرداخت تکراری ممنوع باشد.
-   روش بازگرداندن وجه کارت‌به‌کارت در نسخه فعلی دستی است.

## 20. امنیت و ضدتقلب

-   Bot Token در Secret Store یا سازوکار امن موجود H2MP نگهداری شود.
    

## 21. نصب و مدیریت توسط Installer H2MP

Installer موجود H2MP باید نصب و راه‌اندازی SoosisVpn را مدیریت کند.

الزامات: - افزودن مرحله/بخش نصب ربات به Installer موجود. - دریافت و
اعتبارسنجی Bot Token در مرحله مناسب. - تنظیم ارتباط امن داخلی با H2MP. -
اجرای Migrationهای موردنیاز. - ایجاد سرویس مستقل ربات. - راه‌اندازی
خودکار پس از Reboot. - Health Check و گزارش وضعیت. - مدیریت Log و چرخش
لاگ‌ها. - امکان Restart و Stop مستقل. - امکان به‌روزرسانی نسخه ربات سازگار
با H2MP. - حفظ تنظیمات و اطلاعات در نصب مجدد. - پشتیبانی از Backup و
Restore. - امکان غیرفعال‌سازی یا حذف اجزای ربات بدون آسیب به پنل و
Core. - نصب مجدد نباید داده‌های مشتری، سفارش، کیف پول یا سوابق هدیه را
پاک کند. - خطای نصب ربات نباید نصب یا عملکرد اصلی H2MP را خراب کند.



## 22. پشتیبان‌گیری و بازیابی

Backup موجود H2MP باید داده‌های فروشگاهی و تنظیمات لازم را نیز پوشش
دهد: - کاربران تلگرام و ارتباط آن‌ها با H2MP - محصولات و Snapshot
محصولات - سفارش‌ها و پرداخت‌ها - کیف پول‌ها و عملیات مالی - پاداش وفاداری و
دعوت - سوابق Claim هدایا، حتی پس از حذف اشتراک هدیه - روابط انتساب دعوت
و نماینده - درخواست‌های نمایندگی - کیف پول نمایندگان و پورسانت‌ها -
درخواست‌های برداشت - تنظیمات ربات - اطلاعات لازم برای ادامه پردازش
اعلان‌ها

Restore باید سازگاری Schema و نسخه را بررسی کند و از اجرای دوباره
پرداخت/پاداش/پورسانت پس از بازیابی جلوگیری کند.



## 23. موارد خارج از محدوده

این موارد در نسخه فعلی ساخته نشوند: - خرید اشتراک برای دیگران - فروش
ویژه و کمپین - داشبورد و گزارش مالی پیشرفته - خروجی Excel/CSV - وفاداری
چندسطحی - پشتیبانی چندزبانه؛ فقط فارسی - انتقال اشتراک بین کاربران - کد
معرف دستی؛ فقط لینک - تمدید خودکار - محدودیت تعداد دستگاه مستقل؛ از
محدودیت اتصال موجود H2MP استفاده شود - تشخیص خودکار قطعی سرویس و ارسال
اعلان؛ اطلاع‌رسانی اختلال دستی است - درگاه اینترنتی فعال؛ فعلاً غیرفعال و
برای توسعه بعدی آماده باشد - سیستم خرید اشتراک برای دیگران

## 24. مواردی که تصمیم آن‌ها به مرحله بعد موکول شده

1.  انتخاب ارائه‌دهنده درگاه اینترنتی و تکمیل اتصال آن.
2.  جزئیات فنی Callback، تطبیق مبلغ و شناسه تراکنش پس از انتخاب درگاه.
3.  سیاست نهایی بازپرداخت در شرایطی که پاداش یا پورسانت قبلاً خرج شده
    است؛ پیشنهاد ثبت بدهی و کسر از اعتبارهای بعدی.
4.  جزئیات قیمت‌گذاری و فهرست بسته‌های افزایش حجم و زمان.
5.  زمان‌بندی دقیق اعلان نزدیک انقضا و نزدیک اتمام حجم.
6.  سیاست دقیق حذف محصول هدیه و امکان ساخت محصول جدید مشابه؛ سابقه
    دریافت قبلی باید محفوظ بماند.
7.  جزئیات روش تولید لینک جدید با توجه به امکانات واقعی H2MP.
8.  هر محدودیت یا قاعده مالی اضافه‌ای که پس از بررسی کد فعلی و انتخاب
    درگاه روشن شود.



------------------------------------------------------------------------

# 25. قواعد مالی مرجع

این قواعد مبنای پیاده‌سازی هستند:

  نوع مشتری/پرداخت                             پاداش مشتری   پاداش دعوت‌کننده   پورسانت نماینده
  ------------------------------------------ ------------- ----------------- -----------------
  مشتری عادی، خرید واجد شرایط                          ۱۰٪             ندارد             ندارد
  مشتری عادی با دعوت‌کننده، خرید واجد شرایط             ۱۰٪               ۱۰٪             ندارد
  مشتری منتسب به نماینده، خرید واجد شرایط              ۱۰٪             ندارد               ۳۰٪
  مشتری بدون انتساب، خرید با کیف پول موفق              ۱۰٪             ندارد             ندارد
  مشتری دعوت‌شده، خرید با کیف پول موفق                  ۱۰٪               ۱۰٪             ندارد
  مشتری نماینده، خرید با کیف پول موفق                  ۱۰٪             ندارد               ۳۰٪
  دریافت هدیه رایگان                                 ندارد             ندارد             ندارد
  شارژ کیف پول                                       ندارد             ندارد             ندارد

مبالغ درصدی باید بر اساس مبلغ واجد شرایط و با قاعده گرد کردن ثابت محاسبه
شوند. تعریف دقیق مبلغ پایه (مثلاً مبلغ پس از تخفیف، در صورت وجود قابلیت
تخفیف در آینده) باید در کد به‌صورت یک قاعده مرکزی باشد. در نسخه فعلی
کمپین و تخفیف وجود ندارد.



------------------------------------------------------------------------

# 26. برنامه مرحله‌بندی اجرا

## مرحله صفر --- بررسی و طراحی فنی

-   مطالعه ساختار واقعی H2MP.
-   بررسی APIها و سرویس‌های اشتراک.
-   بررسی مدل کاربران، حجم، زمان، محدودیت اتصال و Subscription.
-   بررسی Installer، Backup، Secret Store، Logging و Service Manager.
-   بررسی قابلیت‌های موجود و شناسایی شکاف‌ها.
-   تهیه نقشه یکپارچه‌سازی و طرح Migration.
-   مشخص کردن قرارداد API داخلی.
-   ارائه گزارش پیش از تغییر کد.

**خروجی:** گزارش معماری و فهرست دقیق تغییرات لازم. در این مرحله کدنویسی
قابلیت‌ها شروع نشود.



## مرحله یک --- زیرساخت ربات

-   اتصال تلگرام.
-   ثبت کاربران.
-   منوی فارسی و هویت بصری SoosisVpn.
-   ارتباط امن با H2MP.
-   تنظیمات پایه و مدیریت خطا.

## مرحله دو --- محصولات و اشتراک

-   ساخت و مدیریت محصول.
-   محصولات پولی و هدیه.
-   محدودیت یک‌بار دریافت هدیه.
-   خرید، تمدید، اشتراک جدید.
-   تحویل Subscription، کانفیگ و QR.
-   حذف اشتراک هدیه پس از اتمام حجم و حفظ سابقه Claim.

## مرحله سه --- سفارش و پرداخت

-   سفارش‌ها.
-   کارت‌به‌کارت و تأیید دستی.
-   شارژ کیف پول با کارت‌به‌کارت.
-   پرداخت سفارش با کیف پول.
-   درگاه اینترنتی به‌صورت غیرفعال و آماده توسعه آتی.

## مرحله چهار --- کیف پول و پاداش

-   کیف پول مشتری.
-   پاداش وفاداری ۱۰٪.
-   قواعد پرداخت واقعی و پرداخت با کیف پول.
-   بازپرداخت و معکوس‌سازی پاداش.

## مرحله پنج --- دعوت و نمایندگی

-   لینک دعوت دائمی.
-   پاداش دعوت ۱۰٪.
-   درخواست و تأیید نمایندگی.
-   لینک نماینده و انتساب مشتری.
-   پورسانت ثابت ۳۰٪.
-   کیف پول مستقل نماینده.
-   درخواست برداشت و تأیید دستی.

## مرحله شش --- امکانات تکمیلی مشتری

-   مرکز اشتراک‌ها.
-   افزایش حجم و زمان.
-   اعلان‌ها.
-   پشتیبانی.
-   مدیریت اشتراک منقضی.

## مرحله هفت --- مدیریت

-   پنل ادمین در ربات.
-   مدیریت ادمین‌ها در پنل وب H2MP.
-   مدیریت کاربران و اشتراک‌ها.
-   رسیدها، برداشت‌ها، هدایا و درخواست‌های نمایندگی.
-   تنظیمات و پیام‌های ربات.

## مرحله هشت --- عملیات و Installer

-   نصب خودکار.
-   مدیریت سرویس.
-   ارتقا و سازگاری نسخه.
-   Backup و Restore.
-   Health Check و Log.

## مرحله نه --- اعتبارسنجی مستقل

-   تست جریان‌های کامل مشتری.
-   تست محصولات پولی و هدیه.
-   تست حذف هدیه و حفظ Claim.
-   تست پرداخت کارت‌به‌کارت.
-   تست پرداخت کیف پول و محاسبه پاداش‌ها.
-   تست جلوگیری از پاداش تکراری.
-   تست انتساب دعوت و نماینده.
-   تست پورسانت و برداشت.
-   تست بازپرداخت.
-   تست تمدید، افزایش حجم و زمان.
-   تست نصب تازه، نصب مجدد، ارتقا و Reboot.
-   تست Backup و Restore.
-   تست هم‌زمانی و خرابی‌های میانی.

------------------------------------------------------------------------

# 27. معیارهای پذیرش و شواهد اتمام

هیچ مرحله‌ای صرفاً با گزارش ایجنت «تمام‌شده» تلقی نشود.

برای هر قابلیت: - تست واحد - تست یکپارچه‌سازی - تست سناریوی خطا - تست
اجرای تکراری - تست هم‌زمانی در عملیات مالی - شواهد Log/نتیجه تست - وضعیت
PASS / FAIL / NOT VERIFIED / BLOCKED

آزمون‌های ضروری نمونه: - یک سفارش موفق فقط یک اشتراک ایجاد کند. -
Callback یا تأیید تکراری، پاداش و پورسانت را تکرار نکند. - دریافت هدیه
دوم توسط همان کاربر رد شود، حتی اگر اشتراک هدیه قبلی حذف شده باشد. -
اتمام حجم هدیه باعث از کار افتادن کانفیگ و حذف اشتراک در H2MP شود، اما
Claim باقی بماند. - پرداخت موفق با کیف پول پاداش‌ها و پورسانت‌های واجد
شرایط را ایجاد کند. - مشتری منتسب به نماینده، پورسانت ۳۰٪ ایجاد کند و
پاداش دعوت به فرد دیگری ندهد. - کیف پول عادی مشتری و کیف پول نماینده
مستقل باشند. - برداشت، موجودی را رزرو کند و رد برداشت آن را آزاد کند. -
بازپرداخت، پاداش‌ها و پورسانت‌های مربوط را به‌درستی معکوس کند. - خرابی ربات
روی پنل و Core اثر مخرب نداشته باشد. - پس از Reboot، ربات خودکار بالا
بیاید. - نصب مجدد و ارتقا داده‌های فروشگاهی را حفظ کنند. - Restore
داده‌های مالی و سوابق هدایا را بدون ایجاد عملیات تکراری بازیابی کند.

------------------------------------------------------------------------

## 28. دستورالعمل شروع کار برای ایجنت در آینده

این سند مجوز شروع فوری پیاده‌سازی نیست. وقتی کاربر صریحاً اجازه شروع داد:

1.  ابتدا کل سند و مخزن فعلی H2MP بررسی شود.
2.  فقط مرحله صفر اجرا شود.
3.  ساختار واقعی و قابلیت‌های موجود کشف شوند؛ هیچ API یا قابلیت فرضی
    ساخته نشود.
4.  هرجا H2MP قابلیت لازم را دارد، همان استفاده شود.
5.  شکاف‌ها و تعارض‌های احتمالی با این سند گزارش شوند.
6.  طرح فنی، Migrationها، قراردادهای API، امنیت، Installer و تست‌ها ارائه
    شوند.
7.  برای مرحله بعد منتظر تأیید صریح کاربر بماند.
8.  مراحل بعدی به ترتیب و با شواهد مستقل پیش بروند.

------------------------------------------------------------------------

# 29. Phase 0.1 — Owner Approved Decisions and Updates

This section is the completed Phase 0.1 baseline and prevails over conflicting older sections. No prior requirement has been removed; where a new decision changes an earlier item, the Phase 0.1 note is applied. Detailed design documents are in `docs/soosisvpn/`.

## 29.1 Owner-approved requirements

1. **Financial percentages and rounding:** loyalty 10%, referral 10%, representative 30%; calculated from actual paid amount after discounts; rounded down (floor) to whole toman; wallet top-ups and free gifts earn no loyalty/referral/representative commissions; financial calculation occurs once per eligible order settlement, including split payments.
2. **Reward precedence:** representative-attributed customer: 30% to representative, no referral reward, customer loyalty 10% remains separate; referred customer: 10% referral + 10% loyalty; unattributed: only 10% loyalty; no reward more than once per eligible settlement.
3. **Gift subscription deletion:** H2MP gains real subscription deletion; on gift volume exhaustion delete the subscription record, keep the H2MP User, and preserve gift claim history permanently.
4. **Product identity:** every product has a permanent unique identity; deleting a gift product preserves historical claims; recreating a product with the same name/settings creates a new product identity that a customer may claim once even if they claimed the deleted product.
5. **Refunds and negative balances:** refunds may create explicit auditable negative balances/debt for customer and representative wallets when credited rewards/commissions were spent; future credits settle debt first; ledger entries are never erased or rewritten; corrections/reversals are auditable and idempotent.
6. **Multiple subscriptions:** one H2MP User may own multiple independent subscriptions; no separate H2MP User per subscription; each subscription has independent link, status, quota, expiration and connection limit; changing/expiring/limiting one must not affect another; existing users/subscriptions remain compatible. Full impact analysis is in `docs/soosisvpn/03-multiple-subscriptions-design.md`.
7. **Customer outputs:** exactly complete Mihomo YAML (`mihomo`), normal Xray JSON (`xray`), normal sing-box JSON (`singbox-full`) and QR Code; adding other formats is forbidden without authorization; reuse H2MP generation capabilities.
8. **Renewal/add-ons:** volume-limited subscription additional volume increases remaining quota and preserves link; unlimited subscription additional time extends expiration and preserves link; operations are atomic, concurrency-safe and subscription-isolated.
9. **Notifications:** expiration at 3 days before, 1 day before and at expiration; traffic at 80%, 90% and full consumption/quota exhaustion; each once per subscription and relevant period; use H2MP authoritative `Used + Reserved` quota evaluation; UTC scheduling/calculations; reset dedupe for new quota periods, quota top-ups and expiration renewals; stop notifications for deleted or revoked subscriptions; existing H2MP admin notification system unchanged; separate Commerce Notification Outbox with retry/dedupe; no exactly-once Telegram delivery claim and no repeated financial effect from retries.
10. **Telegram administrators:** independent of H2MP web-panel administrators; numeric IDs managed in H2MP web panel; all registered Telegram admins initially have equal management permissions (no granular role system in v1); token management and Telegram admin-list management remain available through H2MP web panel; server-side authorization mandatory for every sensitive admin operation; audit all sensitive operations; explicit second confirmation required before finalization of sensitive financial operations including refunds and representative withdrawals; single admin source, no bot-local admin list.
11. **Bot-to-H2MP communication:** same VPS; dedicated Unix Domain Socket with Peer Credentials; no new public network port; bot has no direct DB/Core/Helper Socket/Authd Socket access; narrowly scoped internal API with explicit permissions.
12. **Card-to-card receipts:** never store receipt images in H2MP DB or local filesystem; use one configured private Telegram group shared by all bot admins as destination; bot forwards image to that group; H2MP stores relevant Telegram chat IDs, message IDs, receipt associations, submitter info and review status; customers may submit replacement receipts if original becomes unavailable; preserve all previous receipt records/metadata and never overwrite previous records; each payment has only one final approval/rejection decision with concurrency-safe server-side protection against duplicate/simultaneous admin decisions; design accounts for Telegram forwarding/copy behavior and message unavailability and does not claim permanent image availability.
13. **Refunds/overpayments (final owner decision):** v1 supports full-order refunds only; partial refunds deferred to future version; payment approval exceeding remaining order amount must be rejected; overpayments require explicit administrative review and resolution; overpayments must never be automatically credited to a wallet or generate rewards/commissions.
14. **Discounts/coupons (final owner decision):** no discount or coupon functionality in current version; keep discount-related order fields for future compatibility; discount amounts remain zero in v1; financial calculation base remains actual paid amount after discounts.
15. **Support attachments (final owner decision):** store support message text and relevant metadata in H2MP; use Telegram File IDs for attachments; do not implement permanent support-file storage in H2MP for v1; never guarantee permanent availability of Telegram attachments; allow customers to resend unavailable attachments.
16. **Bot token (final owner decision):** Installer obtains token during installation; store encrypted via existing H2MP Secret Store; authorized web-panel admins may change token; validate with Telegram `getMe`; never expose token in logs, command-line arguments, ordinary config files or error messages; secure provisioning and runtime retrieval. Telegram unavailability must never prevent H2MP core installation; allow H2MP installation without activating the bot; never mark an unvalidated token as valid; provisioning remains retryable; allow subsequent validation/activation and token replacement through H2MP web panel.
17. **Atomicity boundary:** database transactions are atomic only for H2MP database state. External Agent/Authd/Hysteria Core and Telegram effects cannot be atomic with DB commits; coordinate them via transactional outbox, recoverable operation states, reconciliation and compensating actions where appropriate.
18. **Multi-tenancy:** initial version uses only the default H2MP tenant; data model remains tenant-scoped for future feasibility; do not implement multiple storefronts or tenant management in this version.

## 29.2 Technical design decisions

- Final architecture: `docs/soosisvpn/01-final-architecture.md`
- Database/financial design: `docs/soosisvpn/02-database-and-financial-design.md`
- Multiple subscriptions design: `docs/soosisvpn/03-multiple-subscriptions-design.md`
- Internal API contract: `docs/soosisvpn/04-internal-api-contract.md`
- Installer/operations design: `docs/soosisvpn/05-installer-and-operations.md`
- Security/threat model: `docs/soosisvpn/06-security-and-threat-model.md`
- Implementation roadmap: `docs/soosisvpn/07-implementation-roadmap.md`
- Open issues/risks: `docs/soosisvpn/08-open-issues-and-risks.md`
- Owner decisions/closure: `docs/soosisvpn/09-owner-decisions-and-phase0.1-closure.md`

## 29.3 Remaining deferred/verification items

Detailed descriptions, recommendations, blocking status and evidence requirements are in `docs/soosisvpn/08-open-issues-and-risks.md` and `docs/soosisvpn/09-owner-decisions-and-phase0.1-closure.md`, including:
- technical verification of cross-version Authd/Agent capability/protocol compatibility and remote nodes;
- legacy migration mapping for credentials, quotas, usage, user status/expiry;
- snapshot size bounds and real Telegram behavior (receipt messages/File IDs);
- convergence/reconciliation of external Authd/Agent/Core effects with DB outbox/operation state;
- pricing/list of volume/time add-on packages and future gateway provider/callback details (deferred);
- runtime test evidence: Phase 0/0.1 did not execute tests; no production compatibility claim without actual evidence.

**Phase 0.1 status:** documentation/design finalized; no code, migration, runtime configuration or service was changed; Phase 1 has not started and requires explicit owner approval.

------------------------------------------------------------------------

# 30. Phase 0.3 — Design Corrections and Additional Owner Decisions

This section is an English documentation update appended after the Phase 0.2 independent review. It does not remove or silently rewrite prior requirements or historical review findings. Where an older Phase 0.1/0.2 description conflicts with a more precise Phase 0.3 correction, the Phase 0.3 correction is authoritative for that specified area as mapped in `docs/soosisvpn/phase-0.3-design-corrections/README.md`.

## 30.1 New owner decisions incorporated

1. **Sensitive operations independent confirmation:** The Telegram bot may initiate sensitive operations, but final confirmation must occur through the H2MP web panel or an independent confirmation channel; the bot process alone is not sufficient. This applies to refunds, representative withdrawals, overpayment resolution, payment decisions, wallet adjustments and other sensitive financial/irreversible subscription operations. Confirmation tokens must be securely generated, bound to the operation/resource/request, time-limited, one-time consumed, replay-protected and audited. Minimum v1 implementation is authenticated H2MP web-panel session with step-up plus a bound one-time token.
2. **Token rotation v1:** Token replacement/rotation uses a controlled `h2mp-bot` service restart (bounded drain, process exit, systemd restart), not hot reload. In-flight operations are handled safely through DB-authoritative idempotency; the previous active token remains available for explicit rollback until the new token reports healthy; failure/timeout never leaves an ambiguous active state.
3. **Retention correction (Phase 0.7):** The previously stated seven-day application-data retention policy was an assistant misunderstanding, was **never an owner-approved requirement**, and is **withdrawn**. No retention period or automatic deletion rule is imposed by this project. Financial, security and audit records are retained; existing receipt/support attachment architecture is unchanged (receipt images never stored in H2MP; support attachments by Telegram File ID only). Any retention/deletion policy requires explicit owner/legal decision (`OD-14` in `docs/soosisvpn/phase-0.7-final-design-remediation/10-owner-decisions-and-unresolved-items.md`). See also Phase 0.7 `13-retention-policy-correction.md`.

Previously approved owner decisions (10% loyalty / 10% referral / 30% representative, floor to toman, actual paid after discount base, split-payment settlement once, no rewards on top-ups/gifts, gift real subscription deletion preserving User/claims, permanent product identity, negative/debt settlement, multiple independent subscriptions per H2MP User, exact outputs `mihomo`/`xray`/`singbox-full`/QR, atomic volume/time add-ons preserving links, independent/equal-permission Telegram admins, Unix socket peer-credentials, receipt image policy, no discounts/coupons v1, full-order refunds only v1, overpayment rejection/admin review, support File IDs/no permanent storage/no availability guarantee, Telegram-unavailable install without bot activation/never marking invalid token valid/retryable/web-panel control, default tenant only, separate commerce outbox/no exactly-once Telegram claim, and DB transactions not atomic across Agent/Authd/Core/Telegram effects) remain unchanged.

## 30.2 Phase 0.3 correction documents

All deliverables are under `docs/soosisvpn/phase-0.3-design-corrections/`:

- `README.md` — scope, conflict authority map, blocker closure status, index, limitations, Phase 1 gate.
- `01-legacy-migration.md` — exact v17→multi-subscription preflight, deterministic mapping, idempotent Go backfill recorded in `data_migrations`, post-checks and rollback/recovery.
- `02-authd-agent-v2-protocol.md` — exact subscription-aware Authd snapshot v2, CP decision v2, Agent usage/online/offline/kick v2, validation, capability negotiation/gating, mixed-version matrix, upgrade/rollback boundary.
- `03-external-effect-recovery.md` — three-state separation (commercial settlement, external enforcement, notification delivery), `external_effect_outbox` worker/lease/retry/backoff/dead-letter/reconciliation/compensation/operator visibility; corrects the inaccurate "no paid-but-unfulfilled state" claim.
- `04-internal-bot-api-security.md` — exact bot Unix-socket API schemas/bounds/timeouts/error table/idempotency/audit actor mapping and independent confirmation lifecycle; bot has no sensitive financial finalization endpoint.
- `05-installer-token-operations.md` — encrypted token versions/state, `getMe` validation, wizard/web-panel provisioning, controlled restart rotation/rollback, tmpfiles/unit/helper/bundle/doctor/health/backup/restore/upgrade/uninstall and service isolation.
- `06-database-ddl-parity.md` — exact SQLite/PostgreSQL DDL/constraints/indexes/rebuilds, non-null subscription key, append-only ledger triggers/role revokes, locking/retry contract and parity tests.
- `07-retention-data-erasure-policy.md` - historical Phase 0.3 seven-day retention document; its seven-day policy was never owner-approved and is withdrawn/superseded by Phase 0.7 (`13-retention-policy-correction.md`); no automatic deletion is normative.
- `08-acceptance-test-matrix.md` — consolidated measurable acceptance matrix and evidence/status rules.
- `09-remaining-owner-decisions-and-risks.md` — remaining owner/legal decisions, residual technical risks, closure status and Phase 1 gate.

## 30.3 Closure status

- **Specified:** Yes for Phase 0.3 corrections; all six Phase 0.2 critical design blockers are resolved at specification level.
- **Implemented:** No; no source, migration, schema, runtime config, service, dependency or production data was changed.
- **Tested:** No; no tests were executed.
- **Runtime verified:** No; no Linux/VPS/systemd/Authd/Agent/Core/Telegram/SQLite/PostgreSQL runtime evidence was gathered.
- **Historical records:** Phase 0.2 review documents and Phase 0.1 design documents remain preserved; `docs/soosisvpn/README.md` indexes both review and correction sets with authority mapping.
- **Phase 1:** Not authorized. Completing Phase 0.3 does not authorize Phase 1 implementation; explicit owner approval is required.

------------------------------------------------------------------------

# 31. Phase 0.7 — Final Design Remediation Authority and Retention Correction

Phase 0.7 (`docs/soosisvpn/phase-0.7-final-design-remediation/`) is the final normative design authority for all areas it specifies and supersedes conflicting Phase 0.5/0.3/0.2/0.1 text. It is documentation-only: no code, migration, schema, dependency, service, runtime state or production state was changed; no tests or migrations were run; Phase 1 is not authorized.

- It resolves all 15 Phase 0.6 partially resolved findings and all 8 Phase 0.6 new findings at design level (see Phase 0.7 `11-finding-traceability-matrix.md` and `12-phase-0.7-closure-report.md`).
- **Retention correction:** the seven-day application-data retention policy was an assistant misunderstanding and was never owner-approved. It is withdrawn; no automatic deletion or retention period is imposed; financial/security/audit records are retained; receipt/support attachment architecture is unchanged. Retention/deletion for non-financial data is an unresolved owner/legal decision (`OD-14`). Historical audit reports remain preserved unchanged; historical Phase 0.3/0.5 retention text is marked withdrawn/superseded and has no normative effect.
- All previously approved owner business decisions remain unchanged and are not reopened.
- Design status: `RESOLVED` at specification level for Phase 0.7 items; implementation `NOT IMPLEMENTED`; tests `SPECIFIED ONLY`; runtime `NOT VERIFIED`; Phase 1 `NOT AUTHORIZED`; ready for fresh independent Phase 0.8 design audit only.

------------------------------------------------------------------------

**End of document --- SoosisVpn / H2MP**