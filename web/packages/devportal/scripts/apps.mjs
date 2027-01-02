// The Apps pages (/apps/ and one page per app), in English and Arabic: who each app is for,
// what it does, its platforms, how to get it and how it signs in, with screenshots.
//
// The list of apps follows the code and the release workflows: apps/apple (Player for iPhone,
// iPad and Mac, Remote; testflight.yml), apps/android (Player and Remote; play-bundles.yml),
// apps/tv (Apple TV, Android TV, Google TV and Fire TV; testflight.yml, play-bundles.yml,
// tv-release.yml; the Roku channel, apps/tv/roku, built from source until its store listing),
// apps/desktop-player (Player for Windows and Linux; desktop-release.yml),
// apps/desktop (Maktaba, the server with the web app; desktop-release.yml) and web/ (the web
// app and its big-screen view).
//
// Every text is {en, ar}; the parity check (parity.mjs, checkApps) fails the build when one
// language is missing, the Arabic is not Arabic or the English carries Arabic script. Inline
// markup: **bold**, `code` and [text](href) (a "/" href is the page in the same language).
//
// The screenshots are in static/assets/apps/, `<name>-<lang>.webp` (one per language where
// the app was shot in both, else a single `<name>-en.webp` or `<name>-ar.webp`). They were
// taken on made-up test data only: the Apple apps' CI UI tests against MockHome, the Android
// Roborazzi screenshot tests, the desktop Player's off-screen Compose tests against its test
// home (TestHome's MockWebServer), the Roku channel's screen tests (brs-engine against its mock
// home, apps/tv/roku/tests/mockhome.mjs), and, for the web app and the big screen, a scratch home
// seeded with invented libraries or the web app in a headless browser with its API answered
// by invented data. The scan (scan.mjs) checks every image carries no metadata.

const RELEASES = "https://github.com/Hamza-Labs-Core/Maktaba/releases/latest";
const SRC = "https://github.com/Hamza-Labs-Core/Maktaba/tree/main";

/** One text in both languages. */
const t = (en, ar) => ({ en, ar });

/** A screenshot: `file` is the image's name without `-<lang>.webp` (or with it, when the
 * app was shot in one language only); `kind` is "phone" (tall) or "wide". */
const shot = (file, kind, en, ar) => ({ file, kind, alt: t(en, ar) });

// the sign-in, the same in every app that watches or runs a home
const SIGN_IN = [
  {
    p: t(
      "Every app starts at the **home picker**. **On this network** lists the homes that announce themselves on the local network, **Your homes** the ones this device used before, and **By address** takes the address you open Maktaba at in a browser, or a `maktaba://connect` link the home shared. Phones and tablets can also **scan a QR code**, and **Through Maktaba Cloud** reaches a home linked to a cloud account from anywhere. The Android apps and the desktop Player reach a home over HTTPS: the first time one reaches a home on the local network, it shows the home's code, to compare with **Account menu → Connect an app → This home's code** on the home, and from then on trusts only that home's own certificates at its addresses.",
      "يبدأ كل تطبيق من **منتقي الجهاز الرئيسي**. يعرض قسم **على هذه الشبكة** الأجهزة الرئيسية التي تعلن عن نفسها في الشبكة المحلية، ويعرض قسم **أجهزتك الرئيسية** ما استخدمه هذا الجهاز من قبل، ويقبل قسم **بالعنوان** العنوان الذي تفتح به «مكتبة» في المتصفح، أو رابط `maktaba://connect` الذي شاركه الجهاز الرئيسي. ويمكن للهواتف والأجهزة اللوحية أيضًا **مسح رمز QR**، ويصل خيار **عبر سحابة مكتبة** إلى جهاز رئيسي مرتبط بحساب سحابي من أي مكان. وتصل تطبيقات أندرويد ومشغّل سطح المكتب إلى الجهاز الرئيسي عبر HTTPS: في أول مرة يصل فيها أحدها إلى جهاز رئيسي على الشبكة المحلية يعرض رمزه، لتقارنه بـ **قائمة الحساب ← ربط تطبيق ← رمز هذا الجهاز الرئيسي** على الجهاز الرئيسي، ومن بعدها لا يثق إلا بشهادات ذلك الجهاز الرئيسي على عناوينه."
    ),
  },
  {
    p: t(
      "The Apple apps (Player, Remote and Apple TV) reach every home over HTTPS. The first time one reaches a home on the local network, it shows the home's code: compare it with **Account menu → Connect an app → This home's code** on the home, and tap **It matches**. From then on the app trusts only that home's own certificates at its addresses. A home added before is asked about once, on the next connection.",
      "تصل تطبيقات آبل (المشغّل والريموت وApple TV) إلى كل جهاز رئيسي عبر HTTPS. في أول مرة يصل فيها أحدها إلى جهاز رئيسي على الشبكة المحلية يعرض رمز الجهاز الرئيسي: قارنه بـ **قائمة الحساب ← ربط تطبيق ← رمز هذا الجهاز الرئيسي** على الجهاز الرئيسي، ثم اضغط **إنه مطابق**. ومن بعدها لا يثق التطبيق إلا بشهادات ذلك الجهاز الرئيسي على عناوينه. والجهاز الرئيسي المضاف من قبل يُسأل عنه مرة واحدة عند الاتصال التالي."
    ),
  },
  {
    p: t(
      "Then sign in with a username and password, or **with a code**: the device shows a code such as `ABCD-1234` and a QR code, and someone already signed in approves it. In Maktaba Remote, **Approve a TV or device** is at the top of every screen; in Maktaba Player it is under **Profile** (on the Mac, in the **Account** menu); in the web app it is the **Sign in a device** page (`/pair`). The new device is signed in as the person who approved it, with that person's role.",
      "ثم سجّل الدخول باسم المستخدم وكلمة المرور، أو **برمز**: يعرض الجهاز رمزًا مثل `ABCD-1234` ورمز QR، فيوافق عليه شخص سجّل دخوله من قبل. في تطبيق الإدارة عن بُعد يوجد زر **الموافقة على تلفاز أو جهاز** أعلى كل شاشة، وفي المشغّل تجده في **الملف الشخصي** (وعلى الماك في قائمة **الحساب**)، وفي تطبيق الويب هو صفحة **تسجيل دخول جهاز** (`/pair`). ويُسجَّل دخول الجهاز الجديد باسم من وافق عليه، وبالدور نفسه."
    ),
  },
  {
    p: t(
      "A TV that cannot find the home on its network (at a relative's house, or a platform with no local discovery) shows a code from **Maktaba Cloud** instead. It is approved in the same place: the app first asks the home, then the cloud, and asks **Is this your TV?** with the TV's platform and country before approving. The person approving needs no cloud account, only a home with remote access turned on. A TV signed in this way watches as that person but never acts as an admin and cannot sign in other devices. It shows under **Profile → Sessions** (the web app's **Active sessions**) as a TV via a Maktaba Cloud code, and is signed out from there.",
      "التلفاز الذي لا يجد الجهاز الرئيسي في شبكته (في بيت أحد الأقارب، أو على منصة بلا اكتشاف محلي) يعرض بدلًا من ذلك رمزًا من **Maktaba Cloud**. ويُوافق عليه في المكان نفسه: يسأل التطبيق الجهاز الرئيسي أولًا ثم السحابة، ثم يسأل **هل هذا تلفازك؟** مع منصة التلفاز وبلده قبل الموافقة. ولا يحتاج من يوافق إلى حساب سحابي، بل إلى جهاز رئيسي فُعّل فيه الوصول عن بُعد. والتلفاز الذي يسجّل دخوله هكذا يشاهد باسم ذلك الشخص، لكنه لا يتصرّف أبدًا كمسؤول ولا يستطيع تسجيل دخول أجهزة أخرى. ويظهر في **الملف الشخصي ← الجلسات** (صفحة **الجلسات النشطة** في تطبيق الويب) تلفازًا عبر رمز Maktaba Cloud، ومنها يُسجَّل خروجه."
    ),
  },
  {
    p: t(
      "The home enforces every role itself. An app hiding a screen is a convenience, not the rule: a modified app holding a viewer's token is still a viewer.",
      "يفرض الجهاز الرئيسي كل دور بنفسه. أما إخفاء التطبيق لشاشة ما فهو تيسير لا قاعدة: فالتطبيق المعدَّل الذي يحمل رمز مشاهد يبقى مشاهدًا."
    ),
  },
];

const TESTING = t(
  "The apps are in testing and not in the public stores yet. Testers get the Apple apps from **TestFlight** and the Android apps from **Google Play's internal testing**: the home's owner adds each tester, an Apple ID to the TestFlight testers group or a Google account to the testers list. Every release tag uploads a new build to both, which reaches testers as an update. The Windows, Linux and Mac downloads are on the [latest release](" +
    RELEASES +
    ") page, and they update themselves.",
  "التطبيقات قيد الاختبار، وليست في المتاجر العامة بعد. يحصل المختبِرون على تطبيقات آبل من **TestFlight** وعلى تطبيقات أندرويد من **الاختبار الداخلي في Google Play**: يضيف مالك الجهاز الرئيسي كل مختبِر، بمعرّف آبل في مجموعة المختبِرين على TestFlight أو بحساب جوجل في قائمة المختبِرين. ويرفع كل وسم إصدار نسخة جديدة إلى الاثنين، فتصل إلى المختبِرين تحديثًا. أما تنزيلات ويندوز ولينكس والماك فهي في صفحة [أحدث إصدار](" +
    RELEASES +
    ")، وهي تحدّث نفسها."
);

const SHOTS_NOTE = t(
  "Every screenshot on these pages was taken in the dark theme on made-up test data: the Apple apps' screenshots come from their UI tests in CI, which run against a pretend home; the Android ones from the apps' screenshot tests; the Windows and Linux Player's from its screen tests, which also run against a pretend home; the Roku channel's from its screen tests on brs-engine, against a pretend home too; the web app and the big screen from a test home filled with invented libraries. The names, titles and codes in them are test data.",
  "التُقطت كل لقطات الشاشة في هذه الصفحات بالمظهر الداكن وعلى بيانات اختبار مصطنعة: لقطات تطبيقات آبل من اختبارات الواجهة في التكامل المستمر، وهي تعمل على جهاز رئيسي وهمي؛ ولقطات أندرويد من اختبارات لقطات الشاشة في التطبيقين؛ ولقطات المشغّل على ويندوز ولينكس من اختبارات شاشاته، وهي تعمل أيضًا على جهاز رئيسي وهمي؛ ولقطات قناة روكو من اختبارات شاشاتها على brs-engine، على جهاز رئيسي وهمي كذلك؛ ولقطات تطبيق الويب والشاشة الكبيرة من جهاز رئيسي تجريبي مُلئ بمكتبات مختلَقة. فالأسماء والعناوين والرموز فيها كلها بيانات اختبار."
);

/** The pages: the overview (slug "") first, then one page per app. */
export const APPS = [
  {
    slug: "",
    title: t("Maktaba's apps", "تطبيقات مكتبة"),
    card: t("Every app, its platforms and how to get it.", "كل تطبيق ومنصاته وطريقة الحصول عليه."),
    lead: t(
      "Maktaba runs on a computer you own: the home. These apps are how people use it, to watch on a phone, a tablet, a computer or a television, and to run the home. Every app is in English and Arabic, and the Arabic is laid out right to left.",
      "يعمل «مكتبة» على حاسوب تملكه هو الجهاز الرئيسي. وهذه التطبيقات هي ما يستعمله الناس للوصول إليه: للمشاهدة على الهاتف أو الجهاز اللوحي أو الحاسوب أو التلفاز، ولإدارة الجهاز الرئيسي. وكل تطبيق متاح بالعربية والإنجليزية، وتُعرض العربية من اليمين إلى اليسار."
    ),
    sections: [
      {
        h: t("The apps at a glance", "التطبيقات في لمحة"),
        blocks: [
          {
            table: {
              head: [
                t("App", "التطبيق"),
                t("For", "لمن"),
                t("Platforms", "المنصات"),
                t("How to get it", "طريقة الحصول عليه"),
              ],
              rows: [
                [
                  t("[Maktaba Player](/apps/player/)", "[المشغّل](/apps/player/)"),
                  t("anyone who watches", "كل من يشاهد"),
                  t(
                    "iPhone, iPad, Mac, Android phones, foldables and tablets, Windows, Linux",
                    "آيفون، آيباد، ماك، هواتف أندرويد وأجهزته القابلة للطي واللوحية، ويندوز، لينكس"
                  ),
                  t(
                    "TestFlight; Google Play internal testing; the release downloads",
                    "TestFlight؛ الاختبار الداخلي في Google Play؛ تنزيلات الإصدار"
                  ),
                ],
                [
                  t("[Maktaba Remote](/apps/remote/)", "[الإدارة عن بُعد](/apps/remote/)"),
                  t("the home's admins", "مدراء الجهاز الرئيسي"),
                  t(
                    "iPhone, Android phones, foldables and tablets",
                    "آيفون، هواتف أندرويد وأجهزته القابلة للطي واللوحية"
                  ),
                  t(
                    "TestFlight; Google Play internal testing",
                    "TestFlight؛ الاختبار الداخلي في Google Play"
                  ),
                ],
                [
                  t("[Maktaba TV](/apps/tv/)", "[تطبيق التلفاز](/apps/tv/)"),
                  t("watching across the room", "المشاهدة من أنحاء الغرفة"),
                  t(
                    "Apple TV, Android TV, Google TV, Fire TV, LG TVs (webOS), Samsung TVs from 2020, Roku",
                    "آبل تي في، أندرويد تي في، جوجل تي في، فاير تي في، تلفزيونات LG ‏(webOS)، تلفزيونات سامسونج من 2020، روكو"
                  ),
                  t(
                    "TestFlight on the Apple TV; Google Play internal testing, or the signed `.apk` when a release carries one; Amazon's Live App Testing on Fire TV; on an LG TV, the `.ipk` a release carries, until the LG Content Store lists it; Samsung's app store once Samsung approves it; on Roku, built from source and side-loaded until the channel is in Roku's store",
                    "TestFlight على آبل تي في؛ الاختبار الداخلي في Google Play، أو ملف `.apk` الموقَّع حين يتضمنه الإصدار؛ اختبار التطبيق المباشر من أمازون على فاير تي في؛ وعلى تلفاز LG ملف `.ipk` الذي يتضمنه الإصدار، إلى أن يُدرَج في متجر LG Content Store؛ ومتجر تطبيقات سامسونج بعد موافقة سامسونج؛ وعلى روكو، يُبنى من المصدر ويُثبَّت يدويًا إلى أن تصل القناة إلى متجر روكو"
                  ),
                ],
                [
                  t("[Maktaba, the server](/apps/server/)", "[مكتبة، الخادم](/apps/server/)"),
                  t("whoever runs the home", "من يشغّل الجهاز الرئيسي"),
                  t("Mac, Windows, Linux", "ماك، ويندوز، لينكس"),
                  t("the release downloads; it updates itself", "تنزيلات الإصدار؛ ويحدّث نفسه"),
                ],
                [
                  t("[The web app](/apps/web/)", "[تطبيق الويب](/apps/web/)"),
                  t("everyone, and the admin pages", "الجميع، ومعه صفحات الإدارة"),
                  t(
                    "any modern browser; the big screen for a TV",
                    "أي متصفح حديث؛ والشاشة الكبيرة للتلفاز"
                  ),
                  t(
                    "the home's address on port `8088`, or through Maktaba Cloud",
                    "عنوان الجهاز الرئيسي على المنفذ `8088`، أو عبر سحابة مكتبة"
                  ),
                ],
              ],
            },
          },
          { p: TESTING },
          {
            p: t(
              "On Apple devices, open **Privacy Policy** from **Profile** in Player or **Home → This device** in Remote. Apple TV shows a summary under **Settings → Privacy**. To manage or delete your Maktaba Cloud account, open **Through Maktaba Cloud** in Player or Remote, sign in and choose **Manage or delete account**.",
              "على أجهزة آبل، افتح **سياسة الخصوصية** من **الملف الشخصي** في المشغّل أو من **الجهاز الرئيسي ← هذا الجهاز** في الريموت. يعرض Apple TV ملخّصًا في **الإعدادات ← الخصوصية**. لإدارة حسابك السحابي أو حذفه، افتح **عبر Maktaba Cloud** في المشغّل أو الريموت، وسجّل الدخول واختر **إدارة الحساب أو حذفه**."
            ),
          },
        ],
      },
      {
        h: t("Finding the home and signing in", "العثور على الجهاز الرئيسي وتسجيل الدخول"),
        blocks: [
          ...SIGN_IN,
          {
            shots: [
              shot(
                "player-iphone-picker",
                "phone",
                "The home picker on an iPhone: on this network, through Maktaba Cloud, by address",
                "منتقي الجهاز الرئيسي على آيفون: على هذه الشبكة، وعبر سحابة مكتبة، وبالعنوان"
              ),
              shot(
                "player-iphone-code",
                "phone",
                "Signing in with a code on an iPhone: the code TEST-2345 and its QR code",
                "تسجيل الدخول برمز على آيفون: الرمز TEST-2345 ورمز QR الخاص به"
              ),
              shot(
                "web-pair",
                "wide",
                "The web app's Sign in a device page, where a code is typed to approve a device",
                "صفحة تسجيل دخول جهاز في تطبيق الويب، حيث يُكتب الرمز للموافقة على جهاز"
              ),
            ],
          },
        ],
      },
      {
        h: t("In every app", "في كل التطبيقات"),
        blocks: [
          {
            ul: [
              t(
                "**The status strip**: when part of the home is down, every app says so in one strip at the top, naming what is unavailable (playback, Live TV, search or processing), and shows nothing while all is well. The apps read the home's `/status.json`, which the home answers even while its API or its database is down.",
                "**شريط الحالة**: حين يتوقف جزء من الجهاز الرئيسي، يقول ذلك كل تطبيق في شريط واحد أعلى الشاشة، ويسمّي ما لا يعمل (التشغيل أو البث المباشر أو البحث أو المعالجة)، ولا يعرض شيئًا ما دام كل شيء يعمل. وتقرأ التطبيقات ملف `/status.json` من الجهاز الرئيسي، وهو يجيب عنه حتى حين تتوقف واجهته البرمجية أو قاعدة بياناته."
              ),
              t(
                "**Maktaba Cloud in the strip**: when an app reaches the home through Maktaba Cloud (away from home), the same strip also says when remote access or signing in with Maktaba Cloud is down or slow, and shows planned maintenance from a day before it starts, with **Details** to [status.maktaba.tv](https://status.maktaba.tv). The home's own trouble comes first. On the home's own network the cloud's line never shows, and if the status page can't be reached the apps show nothing and play as usual.",
                "**سحابة مكتبة في الشريط**: حين يصل التطبيق إلى الجهاز الرئيسي عبر سحابة مكتبة (خارج المنزل)، يقول الشريط نفسه أيضًا متى يتوقف الوصول عن بُعد أو تسجيل الدخول عبر سحابة مكتبة أو يبطؤ، ويعرض الصيانة المجدولة قبل موعدها بيوم، مع **التفاصيل** إلى [status.maktaba.tv](https://status.maktaba.tv). وتأتي مشكلات الجهاز الرئيسي نفسه أولًا. ولا يظهر سطر السحابة أبدًا على شبكة المنزل، وإن تعذّر الوصول إلى صفحة الحالة لا تعرض التطبيقات شيئًا وتشغّل كالمعتاد."
              ),
              t(
                "**When Maktaba Cloud is down**: the apps keep each account's home list on the device (names and addresses, never a password), so with the cloud unreachable they still show your homes, with the time the list is from, and connect at a saved address. Playing on the home's own network never asks the cloud, a home you are signed in to stays signed in, and a new sign-in uses the home's own username and password or a code. A home that is reconnecting behind the relay is waited for (\"Reconnecting to your home…\") instead of failing at once.",
                "**حين تتوقف سحابة مكتبة**: تحفظ التطبيقات قائمة الأجهزة الرئيسية لكل حساب على الجهاز (الأسماء والعناوين، لا كلمة مرور)، فإن تعذّر الوصول إلى السحابة تبقى أجهزتك ظاهرة مع وقت حفظ القائمة، ويتصل التطبيق بعنوان محفوظ. والتشغيل على شبكة المنزل لا يسأل السحابة أبدًا، ويبقى تسجيل دخولك إلى جهازك الرئيسي قائمًا، ويستعمل تسجيل الدخول الجديد اسم المستخدم وكلمة المرور الخاصين بالجهاز الرئيسي أو رمزًا. وحين يعيد الجهاز الرئيسي اتصاله عبر المُرحِّل ينتظره التطبيق («جارٍ إعادة الاتصال بالجهاز الرئيسي…») بدل أن يفشل فورًا."
              ),
              t(
                "**When an app and the home are too far apart**: a TV app updates when its store releases it, the home whenever it updates itself, so each time an app reaches a home it first reads the home's API level (`GET /api/discovery/home`, before any sign-in). When the home is too old for the app, the app shows **This home needs an update**, naming the home and its version: its admin is told to update it in **Manage → Updates**, anyone else to ask the person who runs it. When the app is too old for the home, it shows **Update this app**, with how in the platform's words (Google Play, the Amazon Appstore, the App Store). Both pages have **Try again** and **Choose another home**, and nothing signs in until they match. Homes from before this check let every app carry on. [API levels](/contributing/api-levels/) explains the contract.",
                "**حين يتباعد التطبيق والجهاز الرئيسي**: يتحدّث تطبيق التلفاز حين يصدره متجره، والجهاز الرئيسي متى حدّث نفسه، لذا يقرأ كل تطبيق مستوى واجهة الجهاز الرئيسي البرمجية أولًا كلما وصل إليه (`GET /api/discovery/home`، قبل أي تسجيل دخول). فإن كان الجهاز الرئيسي أقدم من أن يعمل معه التطبيق، يعرض التطبيق **يحتاج هذا الجهاز الرئيسي إلى تحديث** مع اسم الجهاز وإصداره: يُطلب من مسؤوله تحديثه من **الإدارة ← التحديثات**، ومن غيره أن يطلب ذلك من مسؤوله. وإن كان التطبيق أقدم من أن يعمل مع الجهاز الرئيسي، يعرض **حدِّث هذا التطبيق** مع الطريقة بلغة المنصة (Google Play أو متجر Amazon Appstore أو App Store). وفي الصفحتين **إعادة المحاولة** و**اختيار جهاز رئيسي آخر**، ولا يُسجَّل الدخول حتى يتوافقا. والأجهزة الرئيسية الأقدم من هذا الفحص تترك كل التطبيقات تعمل كالمعتاد. وتشرح صفحة [مستويات الواجهة البرمجية](/contributing/api-levels/) هذا الاتفاق."
              ),
              t(
                '**Signing in to Maktaba Cloud on the web**: the sign-in, create-account and forgot-password pages of app.maktaba.tv show a short check that you\'re a person (Cloudflare Turnstile) before they send; most of the time it passes by itself. The apps on phones, tablets and TVs sign in without it. Too many tries from one network in a minute are paused for a while with "Too many requests. Wait a moment and try again.", in English or Arabic.',
                "**تسجيل الدخول إلى سحابة مكتبة على الويب**: تعرض صفحات تسجيل الدخول وإنشاء الحساب ونسيان كلمة المرور في app.maktaba.tv فحصًا قصيرًا للتحقق من أنك إنسان (Cloudflare Turnstile) قبل الإرسال، وغالبًا ما يمر وحده. وتسجّل التطبيقات على الهواتف والأجهزة اللوحية والتلفزيونات الدخول دونه. وتُوقَف المحاولات الكثيرة من شبكة واحدة في دقيقة لبعض الوقت مع رسالة «طلبات كثيرة. انتظر قليلًا ثم حاول مجددًا.» بالعربية أو الإنجليزية."
              ),
              t(
                "**Maktaba Cloud on the web**: app.maktaba.tv is drawn in maktaba.tv's look (its wordmark, faces, colours and footer), dark or light, in English or Arabic. A visitor who isn't signed in lands on a short page about what Maktaba Cloud does, with Create an account and Sign in; signed in, it opens your homes.",
                "**سحابة مكتبة على الويب**: يظهر app.maktaba.tv بشكل موقع maktaba.tv (شعاره وخطوطه وألوانه وتذييله)، داكنًا أو فاتحًا، بالإنجليزية أو بالعربية. ومن يزوره دون تسجيل الدخول يجد صفحة قصيرة عمّا تقدّمه سحابة مكتبة، فيها إنشاء حساب وتسجيل الدخول؛ ومن سجّل دخوله تُفتح له منازله."
              ),
              t(
                "**Remote play and the plans**: playing at home is free, and so is reaching the home directly from the internet once its router lets it. Playing through Maktaba Cloud's relay (when a direct connection isn't possible) needs a paid plan: **Basic** relays at up to about 3 Mbps on 2 devices at once, with 500 GB a month of fair use after which streams play at lower quality; **Pro** relays at full quality for a monthly allowance, then at Basic's quality. A paid plan never cuts remote play off: on Basic the home converts a relayed video to fit, and when the relay refuses (no plan with the relay, too many devices, the home too busy), the apps say which. The account's **Billing** page shows the plans; their prices come later.",
                "**التشغيل عن بُعد والخطط**: التشغيل في المنزل مجاني، وكذلك الوصول إلى الجهاز الرئيسي مباشرة من الإنترنت حين يسمح جهاز التوجيه بذلك. أما التشغيل عبر وسيط سحابة مكتبة (حين لا يتاح الاتصال المباشر) فيتطلب خطة مدفوعة: **الأساسية** تمرّر بجودة تصل إلى نحو 3 ميغابت في الثانية على جهازين في الوقت نفسه، مع 500 غيغابايت شهريًا من الاستخدام العادل تُشغَّل بعدها البثوث بجودة أقل؛ و**الاحترافية** تمرّر بالجودة الكاملة ضمن حصة شهرية، ثم بجودة الأساسية. لا تقطع أي خطة مدفوعة التشغيل عن بُعد أبدًا: في الأساسية يحوّل الجهاز الرئيسي الفيديو المشغَّل عبر الوسيط ليلائم حدّها، وحين يرفض الوسيط (لا خطة فيها الوسيط، أو أجهزة كثيرة، أو الجهاز الرئيسي مشغول جدًا) تقول التطبيقات السبب. تعرض صفحة **الفوترة** في الحساب الخطط، وتأتي أسعارها لاحقًا."
              ),
              t(
                "**The play queue**: **Play** and **Shuffle** on a library, a series, a season, a collection or a playlist start one queue that the home keeps for each person. **Play next** and **Add to queue** add a video to it, Up next plays from it first, and Home offers **Continue your queue** on every device.",
                "**قائمة الانتظار**: يبدأ زرّا **تشغيل** و**تشغيل عشوائي** في مكتبة أو سلسلة أو موسم أو مجموعة أو قائمة تشغيل قائمةَ انتظار واحدة يحفظها الجهاز الرئيسي لكل شخص. ويضيف إليها **شغّل تاليًا** و**أضف إلى قائمة الانتظار** مقطعًا، ويبدأ «التالي» منها أولًا، وتعرض الرئيسية **تابع قائمة الانتظار** على كل جهاز."
              ),
              t(
                "**Report a problem** in the web app and the Apple and Android apps (Settings or Profile, the account menu, the TVs' settings, and **Report this** on an error screen): it shows everything it will send before it does (the app's log of the last 30 minutes, already scrubbed, the last requests, crashes kept on the device, a screenshot only when you tick it and see it), and the home's admin can reply in **My reports**. **Crash reports to the home** are off until each person turns them on: every app asks once after signing in, with two equal buttons, and nothing leaves the device while the answer is no.",
                "**الإبلاغ عن مشكلة** في تطبيق الويب وتطبيقات آبل وأندرويد (الإعدادات أو الملف الشخصي، وقائمة الحساب، وإعدادات التلفاز، و**الإبلاغ عن هذا** في شاشة الخطأ): يعرض كل ما سيُرسله قبل الإرسال (سجل التطبيق لآخر 30 دقيقة منقّحًا، وآخر الطلبات، والأعطال المحفوظة على الجهاز، ولقطة شاشة فقط إن حدّدتها ورأيتها)، ويمكن لمشرف الجهاز الرئيسي الرد في **بلاغاتي**. أما **تقارير الأعطال إلى الجهاز الرئيسي** فمتوقفة حتى يشغّلها كل شخص: يسأل كل تطبيق مرة واحدة بعد تسجيل الدخول بزرّين متساويين، ولا يغادر الجهازَ شيءٌ ما دام الجواب لا."
              ),
              t(
                "**Also send to Maktaba**: a home's admin can turn on **Let people send problem reports to Maktaba** in **Settings → Usage data** (off by default; it needs the home linked to Maktaba Cloud). Then **Report a problem** offers **Also send to Maktaba so the developers can look**, unticked. A report goes only when its sender ticks it, or when an admin sends it after seeing exactly what will leave the home. Before it leaves, names, video titles, file names, library folders and addresses are removed, and the person shows as user-1; Maktaba keeps it for 90 days. If the cloud can't be reached, the home keeps trying for 7 days. Maktaba's reply shows in the report and in the sender's **My reports**, and **Delete what Maktaba has** deletes every report of the home at Maktaba.",
                "**الإرسال إلى مكتبة أيضًا**: يستطيع مشرف الجهاز الرئيسي تشغيل **السماح بإرسال بلاغات المشكلات إلى مكتبة** من **الإعدادات ← بيانات الاستخدام** (متوقف افتراضيًا، ويحتاج إلى ربط الجهاز الرئيسي بسحابة مكتبة). عندها يعرض **الإبلاغ عن مشكلة** خيار **الإرسال إلى مكتبة أيضًا ليطّلع عليه المطوّرون** غير محدَّد. ولا يُرسل البلاغ إلا إن حدّده مُرسِله، أو أرسله المشرف بعد أن يرى بالضبط ما سيغادر الجهاز الرئيسي. وقبل أن يغادر تُحذف منه الأسماء وعناوين الفيديوهات وأسماء الملفات ومجلدات المكتبات وعناوين الشبكة، ويظهر الشخص باسم user-1، وتحتفظ به مكتبة 90 يومًا. وإن تعذّر الوصول إلى السحابة يواصل الجهاز الرئيسي المحاولة 7 أيام. ويظهر ردّ مكتبة في البلاغ وفي **بلاغاتي** لدى مُرسِله، ويحذف **حذف ما لدى مكتبة** كل بلاغات الجهاز الرئيسي لدى مكتبة."
              ),
            ],
          },
          {
            shots: [
              shot(
                "web-status-strip",
                "wide",
                "The status strip in the web app: playback and Live TV are unavailable right now",
                "شريط الحالة في تطبيق الويب: التشغيل والبث المباشر غير متاحين الآن"
              ),
              shot(
                "androidtv-update-home",
                "wide",
                "Android TV reaching a home too old for it: This home needs an update, naming the home Kitchen and its version",
                "تلفاز أندرويد يصل إلى جهاز رئيسي أقدم منه: يحتاج هذا الجهاز الرئيسي إلى تحديث، مع اسم الجهاز Kitchen وإصداره"
              ),
            ],
          },
        ],
      },
      {
        h: t("How the apps are built", "كيف بُنيت التطبيقات"),
        blocks: [
          {
            p: t(
              "The Player, Remote and TV apps are native and talk to the home's API, the same API the web app uses. Each app's README in the source says how to build and test it.",
              "تطبيقات المشغّل والإدارة عن بُعد والتلفاز تطبيقات أصلية تتصل بواجهة الجهاز الرئيسي البرمجية، وهي الواجهة نفسها التي يستعملها تطبيق الويب. ويشرح ملف README لكل تطبيق في الشيفرة المصدرية طريقة بنائه واختباره."
            ),
          },
          {
            table: {
              head: [t("Apps", "التطبيقات"), t("Built with", "بُني بـ"), t("Source", "المصدر")],
              rows: [
                [
                  t(
                    "Player and Remote for iPhone, iPad and Mac",
                    "المشغّل والإدارة عن بُعد لآيفون وآيباد والماك"
                  ),
                  t("SwiftUI and the shared MaktabaKit", "‏SwiftUI وحزمة MaktabaKit المشتركة"),
                  t(`[\`apps/apple/\`](${SRC}/apps/apple)`, `[\`apps/apple/\`](${SRC}/apps/apple)`),
                ],
                [
                  t("Player and Remote for Android", "المشغّل والإدارة عن بُعد لأندرويد"),
                  t("Jetpack Compose", "‏Jetpack Compose"),
                  t(
                    `[\`apps/android/\`](${SRC}/apps/android)`,
                    `[\`apps/android/\`](${SRC}/apps/android)`
                  ),
                ],
                [
                  t("Player for Windows and Linux", "المشغّل لويندوز ولينكس"),
                  t("Compose for Desktop", "‏Compose for Desktop"),
                  t(
                    `[\`apps/desktop-player/\`](${SRC}/apps/desktop-player)`,
                    `[\`apps/desktop-player/\`](${SRC}/apps/desktop-player)`
                  ),
                ],
                [
                  t("Apple TV", "آبل تي في"),
                  t("SwiftUI and AVKit", "‏SwiftUI وAVKit"),
                  t(
                    `[\`apps/tv/tvos/\`](${SRC}/apps/tv/tvos)`,
                    `[\`apps/tv/tvos/\`](${SRC}/apps/tv/tvos)`
                  ),
                ],
                [
                  t("Android TV, Google TV and Fire TV", "أندرويد تي في وجوجل تي في وفاير تي في"),
                  t("Compose for TV and Media3", "‏Compose for TV وMedia3"),
                  t(
                    `[\`apps/tv/android/\`](${SRC}/apps/tv/android)`,
                    `[\`apps/tv/android/\`](${SRC}/apps/tv/android)`
                  ),
                ],
                [
                  t("Roku", "روكو"),
                  t("BrightScript and SceneGraph", "‏BrightScript وSceneGraph"),
                  t(
                    `[\`apps/tv/roku/\`](${SRC}/apps/tv/roku)`,
                    `[\`apps/tv/roku/\`](${SRC}/apps/tv/roku)`
                  ),
                ],
                [
                  t("Maktaba, the server app", "مكتبة، تطبيق الخادم"),
                  t("Tauri 2 around the web app", "‏Tauri 2 حول تطبيق الويب"),
                  t(
                    `[\`apps/desktop/\`](${SRC}/apps/desktop)`,
                    `[\`apps/desktop/\`](${SRC}/apps/desktop)`
                  ),
                ],
                [
                  t("The web app and the big screen", "تطبيق الويب والشاشة الكبيرة"),
                  t("React, TypeScript and Vite", "‏React وTypeScript وVite"),
                  t(`[\`web/\`](${SRC}/web)`, `[\`web/\`](${SRC}/web)`),
                ],
              ],
            },
          },
          { p: SHOTS_NOTE },
        ],
      },
    ],
  },

  {
    slug: "player",
    title: t("Maktaba Player", "المشغّل"),
    card: t(
      "Watch: libraries, series, search, Live TV and your history, on phones, tablets and computers.",
      "للمشاهدة: المكتبات والسلاسل والبحث والبث المباشر وسجلّك، على الهواتف والأجهزة اللوحية والحواسيب."
    ),
    lead: t(
      "Maktaba Player is the app for watching. It browses the home's libraries and series, searches what is said in the videos, plays the Live TV channels, and picks up where you stopped on any device.",
      "المشغّل، واسمه بالإنجليزية Maktaba Player، هو تطبيق المشاهدة. يتصفح مكتبات الجهاز الرئيسي وسلاسله، ويبحث فيما يُقال داخل المقاطع، ويشغّل قنوات البث المباشر، ويكمل من حيث توقفت على أي جهاز."
    ),
    sections: [
      {
        h: t("Who it is for", "لمن هذا التطبيق"),
        blocks: [
          {
            p: t(
              "Anyone with an account on a home, whatever the role. It shows only the libraries and channels that account may see, and **Live TV** appears only when the person may watch a channel.",
              "لكل من له حساب على جهاز رئيسي، أيًّا كان دوره. ولا يعرض إلا المكتبات والقنوات التي يحق لذلك الحساب رؤيتها، ولا يظهر **البث المباشر** إلا حين يُسمح للشخص بمشاهدة قناة."
            ),
          },
        ],
      },
      {
        h: t("What it does", "ماذا يفعل"),
        blocks: [
          {
            ul: [
              t(
                "**Home**: what you were watching, the next lesson of each series you are in, what was added lately, and the rows the home suggests.",
                "**الرئيسية**: ما كنت تشاهده، والدرس التالي من كل سلسلة تتابعها، وما أُضيف حديثًا، والصفوف التي يقترحها الجهاز الرئيسي."
              ),
              t(
                "**Libraries**: each library with its series, collections, playlists and videos, filtered and sorted, with **Play** and **Shuffle**; a series shuffles too. Pin the libraries you use most.",
                "**المكتبات**: كل مكتبة بسلاسلها ومجموعاتها وقوائم تشغيلها ومقاطعها، مع التصفية والترتيب، ومعها **تشغيل** و**تشغيل عشوائي**؛ ويمكن تشغيل السلسلة عشوائيًا أيضًا. وثبّت المكتبات التي تستعملها أكثر."
              ),
              t(
                "**The play queue**: **Play next** and **Add to queue** on a video, Up next from the queue first, and **Continue your queue** on Home. On Android, **Save as smart playlist** on a library's filters.",
                "**قائمة الانتظار**: **شغّل تاليًا** و**أضف إلى قائمة الانتظار** في المقطع، ويبدأ «التالي» من قائمة الانتظار أولًا، و**تابع قائمة الانتظار** في الرئيسية. وعلى أندرويد **الحفظ كقائمة تشغيل ذكية** من مرشّحات المكتبة."
              ),
              t(
                "**Live TV**: **Now**, with what is on each channel and how far it has gone, and the **Guide**; choose a channel to watch it live. A programme in the guide opens its details, with **Open video**, **Open series** and **Open library**. On Windows and Linux a channel plays with the same engine as the videos, libmpv: the next channel starts in the same player, its last picture held until the new one's first, and **Back to live** after a pause goes back to the live edge.",
                "**البث المباشر**: قسم **الآن** بما يُعرض على كل قناة ومقدار ما مضى منه، و**الدليل**؛ اختر قناة لتشاهدها مباشرة. ويفتح البرنامج في الدليل تفاصيله، ومعها **افتح الفيديو** و**افتح السلسلة** و**افتح المكتبة**. وعلى ويندوز ولينكس تُشغَّل القناة بالمحرّك نفسه الذي تُشغَّل به المقاطع، مكتبة libmpv: تبدأ القناة التالية في المشغّل نفسه وتبقى آخر صورة ظاهرة حتى تظهر أول صورة من القناة الجديدة، و**العودة إلى البث المباشر** بعد الإيقاف المؤقت تعود إلى أحدث نقطة في البث."
              ),
              t(
                "**Search**: titles and transcripts; a transcript result plays the video at that moment. On Android and on Windows and Linux, suggestions as you type say what each one is (an earlier search, a word, a video's title, which opens it, or a speaker); **Did you mean** offers the closest spelling when a search finds few videos; **Filters** count the videos found by library, language, speaker, year and length (in a sheet on a phone, as chips above the results on a computer), several at once, each removable, with **Clear all filters**; and **Sort by** orders the results by relevance, newest or most matches.",
                "**البحث**: في العناوين والنصوص المفرَّغة؛ ونتيجة النص تشغّل المقطع عند تلك اللحظة. وعلى أندرويد وعلى ويندوز ولينكس تبيّن الاقتراحات أثناء الكتابة نوع كلٍّ منها (بحث سابق، أو كلمة، أو عنوان مقطع يفتحه، أو متحدث)؛ ويعرض **هل تقصد** أقرب كتابة حين يجد البحث مقاطع قليلة؛ وتعدّ **التصفية** المقاطع التي وُجدت حسب المكتبة واللغة والمتحدث والسنة والمدة (في لوحة منبثقة على الهاتف، وفي شرائح فوق النتائج على الحاسوب)، ويمكن اختيار عدة مرشّحات معًا وإزالة كلٍّ منها، ومعها **إزالة كل عوامل التصفية**؛ ويرتّب **الترتيب حسب** النتائج حسب الأقرب صلة أو الأحدث أو الأكثر مطابقات."
              ),
              t(
                "**AI mode** (Android, Windows and Linux): Search has two tabs, **Results** and **AI mode**. AI mode asks the home's language model a question, only once its tab is opened or asked from. The passages it reads show at once; the answer follows sentence by sentence, each with a chip per passage it cites that plays the video from that moment. A follow-up carries the earlier questions and answers. When the passages do not answer, it says so and keeps them shown; a home without a language model says where an admin sets one up, with the help page.",
                "**وضع الذكاء الاصطناعي** (أندرويد وويندوز ولينكس): للبحث تبويبان، **النتائج** و**وضع الذكاء الاصطناعي**. يسأل وضع الذكاء الاصطناعي نموذج اللغة في الجهاز الرئيسي، ولا يسأله إلا حين يُفتح تبويبه أو يُسأل منه. تظهر المقاطع التي يقرؤها فورًا، ثم تتبعها الإجابة جملةً جملة، ومع كل جملة شريحة لكل مقطع تستشهد به تشغّل المقطع من تلك اللحظة. ويحمل السؤال التالي الأسئلة والإجابات السابقة. وحين لا تجيب المقاطع يقول ذلك ويُبقيها ظاهرة؛ وفي جهاز رئيسي بلا نموذج لغة يبيّن أين يُعدّه المسؤول، مع صفحة المساعدة."
              ),
              t(
                "**Search help** (iPhone, iPad and Mac): suggestions as you type, each saying what it is (an earlier search, a word, a video's title, which opens the video, or a speaker); **Did you mean** over the results when a search finds few videos, one tap away; **Filters**, a sheet with the counts of the videos found by library, language, speaker, year and length, several combined, the filters in use each removable or cleared together; and the order: relevance, newest or most matches.",
                "**مساعدة البحث** (آيفون وآيباد وماك): اقتراحات أثناء الكتابة يبيّن كلٌّ منها نوعه (بحث سابق، أو كلمة، أو عنوان مقطع يفتح المقطع، أو متحدث)؛ و**هل تقصد** فوق النتائج حين يجد البحث مقاطع قليلة، بنقرة واحدة؛ و**التصفية**، لوحة بأعداد المقاطع التي وُجدت حسب المكتبة واللغة والمتحدث والسنة والمدة، يُجمع بين أكثر من واحد منها، ويُزال كل مرشّح مستخدم وحده أو تُزال كلها معًا؛ والترتيب: الأقرب صلة أو الأحدث أو الأكثر مطابقات."
              ),
              t(
                "**Across languages** (Android, iPhone, iPad, Mac, Windows and Linux): a search also looks for its translation into the library's other language, an English search in Arabic and an Arabic one in English, and the results name it quietly under **Also searched**. Matches of the words typed come first. The home translates with a small model of its own, once per query.",
                "**عبر اللغتين** (أندرويد وآيفون وآيباد وماك وويندوز ولينكس): يبحث البحث أيضًا بترجمته إلى لغة المكتبة الأخرى، فالبحث بالإنجليزية يبحث بالعربية والبحث بالعربية يبحث بالإنجليزية، وتذكرها النتائج بهدوء تحت **بحثنا أيضًا عن**. وتأتي مطابقات الكلمات المكتوبة أولًا. ويترجم الجهاز الرئيسي بنموذج صغير خاص به، مرة لكل استعلام."
              ),
              t(
                "**AI mode** (iPhone, iPad and Mac): Search's second tab, beside **Results**. Ask a question and the home's own language model answers from the passages of your libraries: the sources show first, each opening the player at its passage, then the answer sentence by sentence, each with its citations, which play the video from the cited moment. While another answer is being written, the question's place in line shows. Follow-ups go in the same tab, with the conversation so far, and **New question** starts again. When the passages do not answer, it says so and keeps them shown. A home without a language model says so in the tab (an admin is told where to set one up, with the help page), as does a home where an admin turned AI mode off, or one too old to have it.",
                "**وضع الذكاء الاصطناعي** (آيفون وآيباد وماك): التبويب الثاني في البحث، بجانب **النتائج**. اطرح سؤالًا فيجيب نموذج اللغة في الجهاز الرئيسي نفسه من مقاطع مكتباتك: تظهر المصادر أولًا، ويفتح كلٌّ منها المشغّل عند مقطعه، ثم الجواب جملةً جملة، ولكل جملة استشهاداتها التي تشغّل المقطع من اللحظة المستشهد بها. وما دام جوابٌ آخر يُكتب، يظهر دور السؤال في الانتظار. وأسئلة المتابعة في التبويب نفسه، مع المحادثة حتى الآن، و**سؤال جديد** يبدأ من جديد. وإن لم تُجب المقاطع عن السؤال قال ذلك وأبقاها ظاهرة. والجهاز الرئيسي الذي لا نموذج لغة فيه يقول ذلك في التبويب (ويُخبَر المسؤول أين يُعدّه، مع صفحة المساعدة)، وكذلك الجهاز الرئيسي الذي أوقف فيه مسؤولٌ هذا الوضع، أو الأقدم من أن يكون فيه."
              ),
              t(
                "**Profile**: watch history, favorites, playlists and sessions, **Approve a TV or device**, switch home, and this device's theme, language and playback settings. On the Mac, **Language** picks English, Arabic or the system's language in the Player itself: it asks first, in both languages, then starts the Player again in the one chosen.",
                "**الملف الشخصي**: سجل المشاهدة والمفضلة وقوائم التشغيل والجلسات، و**الموافقة على تلفاز أو جهاز**، وتبديل الجهاز الرئيسي، وإعدادات المظهر واللغة والتشغيل على هذا الجهاز. وعلى الماك يختار خيار **اللغة** الإنجليزية أو العربية أو لغة النظام من داخل المشغّل نفسه: يسأل أولًا باللغتين، ثم يعيد تشغيل المشغّل باللغة المختارة."
              ),
              t(
                "**Watching**: subtitles and audio tracks, the next lesson, AirPlay and Picture in Picture on Apple devices, **Cast** to a Chromecast or a Google TV from an iPhone or iPad (the TV list keeps AirPlay first, and the TV plays and reports where it is by itself, so the phone can lock), picture in picture, sound with the screen off and **Cast** to a Chromecast or a Google TV on Android (the TV plays and reports where it is by itself, so the phone can lock). On the Mac the video fills the window and the **Playback** menu has the keys. On Windows and Linux: the **Audio**, **Subtitles** and **Quality** menus, Up next, and the keys below; the Player plays with libmpv, which it carries, so a home that knows its `desktop-mpv` profile sends MKV, HEVC (10-bit too), AV1, AC-3, E-AC-3, DTS and 5.1 or 7.1 sound as they are instead of converting them first, and a file that does not play as it is opens once more converted. At start the Player also tells the home what this machine plays smoothly: which codecs its graphics card decodes, how sharp a picture its processor keeps up with, and how many speakers its sound has, so a slower laptop gets a smooth version of a 4K film instead of a stuttering one, and a converted film keeps its 5.1 sound on 5.1 speakers. **Profile → Playback → Video engine** keeps **Automatic** (libmpv, and the older JavaFX engine only when libmpv cannot start on the computer) or chooses the **Older engine** for the next video, for a computer where videos do not play well; **Learn more** opens the home's help on it. On a file played as it is, **Subtitles** lists the home's subtitles (a file beside the video, Maktaba's transcription), then the file's own tracks, **In the file**, Blu-ray and DVD pictures included, all drawn by mpv, Arabic joined and right to left; **Profile → Playback** sets **Subtitle size** and **Subtitle colour** (white or yellow) for subtitles without their own styling.",
                "**المشاهدة**: الترجمات ومسارات الصوت، والدرس التالي، وAirPlay وصورة داخل صورة على أجهزة آبل، و**البث** إلى Chromecast أو Google TV من آيفون أو آيباد (تُبقي قائمة أجهزة التلفاز AirPlay أولًا، ويشغّل التلفاز ويبلّغ عن موضعه بنفسه، فيمكن قفل الهاتف)، وصورة داخل صورة واستمرار الصوت مع إطفاء الشاشة و**البث** إلى Chromecast أو Google TV على أندرويد (يشغّل التلفاز ويبلّغ عن موضعه بنفسه، فيمكن قفل الهاتف). وعلى الماك يملأ المقطع النافذة، وفي قائمة **التشغيل** اختصارات لوحة المفاتيح. وعلى ويندوز ولينكس: قوائم **الصوت** و**الترجمة** و**الجودة**، و«التالي»، والمفاتيح المبيّنة أدناه؛ ويشغّل المشغّل المقاطع بمكتبة libmpv التي يحملها معه، فالجهاز الرئيسي الذي يعرف ملف العميل `desktop-mpv` يرسل ملفات MKV وHEVC (بعمق 10 بت أيضًا) وAV1 وAC-3 وE-AC-3 وDTS والصوت 5.1 أو 7.1 كما هي بدل تحويلها أولًا، والملف الذي لا يعمل كما هو يُفتح مرة أخرى محوَّلًا. ويخبر المشغّل الجهاز الرئيسي أيضًا عند بدء تشغيله بما يشغّله هذا الحاسوب بسلاسة: أيّ المرمِّزات تفكّها بطاقة الرسوميات، وأيّ دقة صورة يواكبها المعالج، وكم سماعة في صوته، فيحصل الحاسوب المحمول الأبطأ على نسخة سلسة من فيلم بدقة 4K بدل نسخة متقطّعة، ويحتفظ الفيلم المحوَّل بصوته 5.1 على سماعات 5.1. ويُبقي **الملف الشخصي ← التشغيل ← محرّك الفيديو** على **تلقائي** (libmpv، ولا يُستخدم محرّك JavaFX الأقدم إلا حين يتعذّر على libmpv أن يعمل على الحاسوب)، أو يختار **المحرّك الأقدم** للفيديو التالي، لحاسوب لا تُعرض عليه المقاطع جيدًا؛ و**اعرف المزيد** يفتح مساعدة الجهاز الرئيسي عنه. وللملف الذي يُشغَّل كما هو، تسرد قائمة **الترجمة** ترجمات الجهاز الرئيسي (ملف بجانب الفيديو، وتفريغ مكتبة الصوتي)، ثم مسارات الملف نفسه، **في الملف**، ومنها صور Blu-ray وDVD، ويرسمها كلها mpv، والعربية متصلة الحروف من اليمين إلى اليسار؛ ويضبط **الملف الشخصي ← التشغيل** **حجم الترجمة** و**لون الترجمة** (أبيض أو أصفر) للترجمات التي ليس لها تنسيق خاص."
              ),
              t(
                "**Subtitles on iPhone, iPad, the Mac, Android, Windows and Linux**: **Profile** sets the **Subtitle size** and the **Subtitle font**. **With vowel marks (automatic)** adds guessed vowel marks to Arabic subtitles; Quran verses the home recognises are left without them.",
                "**الترجمة على آيفون وآيباد والماك وأندرويد وويندوز ولينكس**: يضبط **الملف الشخصي** **حجم الترجمة** و**خط الترجمة**. ويضيف **مع التشكيل (آلي)** تشكيلًا آليًا إلى الترجمة العربية؛ والآيات التي يتعرّف عليها الجهاز الرئيسي تبقى بلا تشكيل مضاف."
              ),
              t(
                "**The status strip**: when the home's streaming is down, the Player says so before you press play.",
                "**شريط الحالة**: حين يتوقف البث في الجهاز الرئيسي، يقول المشغّل ذلك قبل أن تضغط على التشغيل."
              ),
              t(
                "**Crash reports and Report a problem** (iPhone, iPad, Mac and Android; on Windows and Linux in the **Account** and **Help** menus and **Report this** on an error, without a screenshot): after signing in, the Player asks once whether to **send crash reports** to the home, with two equal buttons; it stays off until you say yes, and **Profile** keeps the switch. **Report a problem** in Profile (and **Report this** on an error screen) shows everything it will send before it does: the app's log of the last 30 minutes, already scrubbed, the last requests, the crashes kept on the device, and a screenshot only when you tick it and see it. It goes to the home's admin, who can reply in **My reports**.",
                "**تقارير الأعطال والإبلاغ عن مشكلة** (آيفون وآيباد والماك وأندرويد؛ وعلى ويندوز ولينكس في قائمتَي **الحساب** و**المساعدة** و**الإبلاغ عن هذا** عند الخطأ، دون لقطة شاشة): بعد تسجيل الدخول يسأل المشغّل مرة واحدة هل **يرسل تقارير الأعطال** إلى الجهاز الرئيسي، بزرّين متساويين؛ وتبقى متوقفة حتى توافق، ومفتاحها في **الملف الشخصي**. ويعرض **الإبلاغ عن مشكلة** في الملف الشخصي (و**الإبلاغ عن هذا** في شاشة الخطأ) كل ما سيُرسله قبل الإرسال: سجل التطبيق لآخر 30 دقيقة منقّحًا، وآخر الطلبات، والأعطال المحفوظة على الجهاز، ولقطة شاشة فقط إن حدّدتها ورأيتها. ويصل البلاغ إلى مشرف الجهاز الرئيسي، ويمكنه الرد عليك في **بلاغاتي**."
              ),
            ],
          },
          {
            p: t(
              "The layout follows the window: a tab bar on an iPhone and a sidebar on an iPad and the Mac; on Windows and Linux a rail at the start side (the right in Arabic) with **Home**, **Libraries**, **Live TV**, **Search** and **Profile**, each keeping its own pages; on Android a bar at the bottom of a phone, a rail or a drawer on a wider window, the list beside the page on a tablet, and the screen split at the hinge of a half-folded foldable. On Windows and Linux the window has Maktaba's own dark title bar: the menu button (**Account**, **Big screen**, **Language** and **Help**, in the Player's language), the app's name, **Big screen** and **Help**, with the system's own minimize, maximize and close; every question the Player asks, such as signing out, comes in its own dark dialog. On the Mac the sidebar marks the section you are in with brass, with **Profile** at its bottom; drag a section to reorder it or hide it from its menu, and ⌘1 to ⌘5 follow its order. In Arabic the sidebar and the window's buttons are at the right.",
              "يتبع التصميم النافذة: شريط تبويب على آيفون وشريط جانبي على آيباد والماك؛ وعلى ويندوز ولينكس شريط في جهة البداية (اليمين بالعربية) فيه **الرئيسية** و**المكتبات** و**البث المباشر** و**البحث** و**الملف الشخصي**، ويحتفظ كل قسم بصفحاته؛ وعلى أندرويد شريط أسفل شاشة الهاتف، وشريط أو درج جانبي في النافذة الأعرض، والقائمة بجانب الصفحة على الجهاز اللوحي، والشاشة مقسومة عند مفصل الجهاز القابل للطي حين يكون نصف مطوي. وعلى ويندوز ولينكس للنافذة شريط عنوان داكن خاص بمكتبة: زر القائمة (**الحساب** و**الشاشة الكبيرة** و**اللغة** و**المساعدة**، بلغة المشغّل)، واسم التطبيق، و**الشاشة الكبيرة** و**المساعدة**، مع أزرار النظام نفسه للتصغير والتكبير والإغلاق؛ وكل سؤال يطرحه المشغّل، كتسجيل الخروج، يأتي في نافذة حوار داكنة خاصة به. وعلى الماك يميّز الشريط الجانبي القسم الذي أنت فيه بالنحاسي، و**الملف الشخصي** في أسفله؛ اسحب قسمًا لتغيير ترتيبه أو أخفِه من قائمته، وتتبع ⌘1 إلى ⌘5 ترتيبه. وفي العربية يكون الشريط الجانبي وأزرار النافذة على اليمين."
            ),
          },
        ],
      },
      {
        h: t("Keys on Windows and Linux", "المفاتيح على ويندوز ولينكس"),
        blocks: [
          {
            table: {
              head: [t("While watching", "أثناء المشاهدة"), t("Key", "المفتاح")],
              rows: [
                [t("Play or pause", "تشغيل أو إيقاف مؤقت"), t("`Space`", "`Space`")],
                [
                  t(
                    "Back or forward 10 seconds (30 with Shift)",
                    "رجوع أو تقدّم 10 ثوانٍ (30 مع Shift)"
                  ),
                  t("`←` and `→`, mirrored in Arabic", "`←` و`→`، معكوسان بالعربية"),
                ],
                [t("Volume", "مستوى الصوت"), t("`↑` and `↓`", "`↑` و`↓`")],
                [t("Next episode", "الحلقة التالية"), t("`N`", "`N`")],
                [t("Subtitles", "الترجمة"), t("`S`", "`S`")],
                [t("Mute", "كتم الصوت"), t("`M`", "`M`")],
                [t("Full screen", "ملء الشاشة"), t("`F`", "`F`")],
                [t("Big screen", "الشاشة الكبيرة"), t("`F11`", "`F11`")],
                [
                  t(
                    "Leave full screen, or close the video",
                    "الخروج من ملء الشاشة، أو إغلاق المقطع"
                  ),
                  t("`Esc`", "`Esc`"),
                ],
              ],
            },
          },
          {
            p: t(
              "Anywhere in the app, `Ctrl+F` or `/` opens Search, and `Alt+←` (or the mouse's back button) goes back a page.",
              "وفي أي مكان من التطبيق يفتح `Ctrl+F` أو `/` البحث، ويعود `Alt+←` (أو زر الرجوع في الفأرة) صفحة إلى الوراء."
            ),
          },
        ],
      },
      {
        h: t("Platforms and how to get it", "المنصات وطريقة الحصول عليه"),
        blocks: [
          {
            table: {
              head: [
                t("Platform", "المنصة"),
                t("App", "التطبيق"),
                t("How to get it", "طريقة الحصول عليه"),
              ],
              rows: [
                [
                  t("iPhone and iPad", "آيفون وآيباد"),
                  t("Maktaba Player (one app for both)", "المشغّل (تطبيق واحد للجهازين)"),
                  t("TestFlight", "‏TestFlight"),
                ],
                [
                  t("Mac (macOS 15 or later, Apple silicon)", "ماك (macOS 15 أو أحدث، بمعالج آبل)"),
                  t("Maktaba Player for Mac", "المشغّل للماك"),
                  t("TestFlight", "‏TestFlight"),
                ],
                [
                  t(
                    "Android phones, foldables and tablets (Android 8 or later)",
                    "هواتف أندرويد وأجهزته القابلة للطي واللوحية (أندرويد 8 أو أحدث)"
                  ),
                  t("Maktaba Player", "المشغّل"),
                  t("Google Play internal testing", "الاختبار الداخلي في Google Play"),
                ],
                [
                  t("Windows 10 or later (x86-64)", "ويندوز 10 أو أحدث (x86-64)"),
                  t("Maktaba Player", "المشغّل"),
                  t(
                    `\`Maktaba-Player_<v>_x64.msi\` from the [latest release](${RELEASES}); it updates itself, and its setup is in Maktaba's colours, in Arabic where Windows is`,
                    `\`Maktaba-Player_<v>_x64.msi\` من [أحدث إصدار](${RELEASES})؛ ويحدّث نفسه، ويأتي إعداده بألوان مكتبة، وبالعربية حيث يكون ويندوز بالعربية`
                  ),
                ],
                [
                  t("Linux (x86-64 and ARM64)", "لينكس (x86-64 وARM64)"),
                  t("Maktaba Player", "المشغّل"),
                  t(
                    `the \`.deb\` or \`.rpm\` from the [latest release](${RELEASES}); it updates itself`,
                    `ملف \`.deb\` أو \`.rpm\` من [أحدث إصدار](${RELEASES})؛ ويحدّث نفسه`
                  ),
                ],
              ],
            },
          },
        ],
      },
      { h: t("Signing in", "تسجيل الدخول"), blocks: SIGN_IN.slice(0, 3) },
      {
        h: t("A child's account on a TV", "حساب طفل على التلفاز"),
        blocks: [
          {
            p: t(
              "Sign the TV in with the child's own account: the home then shows it only what the child's limits allow, on every TV, through the cloud and on a cast, and the TV cannot get around them. Something hidden, opened from a link, shows **This isn't available** with the limit and **Ask a parent**, which takes the remote's focus; a parent answers from Maktaba on their phone, and a yes opens it on the TV without a restart. **Account** says that a parent manages the account, and its content limit. On Samsung, LG and Roku there is no parent PIN to type on the remote; the Apple TV, Android TV and Fire TV apps also take the guardian's PIN. When the child's watching time ends, the video stops where it is and the TV says so, with when watching opens again; the child can ask a parent for 15, 30 or 60 more minutes, and a yes plays the video again from where it stopped. Before that, once 15 minutes or fewer are left today, the player shows how much is left in a corner and warns at five minutes and at one minute, by the home's own count. Developers: [Parental controls](/contributing/parental-controls/).",
              "سجّل دخول التلفاز بحساب الطفل نفسه: عندها لا يعرض عليه الجهاز الرئيسي إلا ما تسمح به حدود الطفل، على كل تلفاز، وعبر السحابة وعند البث، ولا يستطيع التلفاز الالتفاف عليها. وما كان مخفيًا وفُتح من رابط يعرض **هذا غير متاح** مع الحد و**اطلب من أحد الوالدين**، الذي يأخذ تركيز جهاز التحكم؛ ويرد أحد الوالدين من مكتبة على هاتفه، والموافقة تفتحه على التلفاز دون إعادة تشغيل. وتقول **الحساب** إن أحد الوالدين يدير الحساب، وحدّ المحتوى فيه. ولا يوجد على سامسونج وإل جي وروكو رمز للوالدين يُكتب بجهاز التحكم؛ وتقبل تطبيقات آبل تي في وأندرويد تي في وفاير تي في رمز الولي أيضًا. وحين ينتهي وقت مشاهدة الطفل يتوقف الفيديو حيث هو ويقول التلفاز ذلك، ومتى تعود المشاهدة؛ ويستطيع الطفل أن يطلب من أحد والديه 15 أو 30 أو 60 دقيقة إضافية، والموافقة تشغّل الفيديو مجددًا من حيث توقف. وقبل ذلك، حين يبقى 15 دقيقة أو أقل من وقت اليوم، يُظهر المشغّل في زاوية كم بقي، وينبّه عند خمس دقائق وعند دقيقة واحدة، بحساب الجهاز الرئيسي نفسه. للمطورين: [الرقابة الأبوية](/contributing/parental-controls/)."
            ),
          },
        ],
      },
      {
        h: t("Screenshots", "لقطات الشاشة"),
        blocks: [
          {
            shots: [
              shot(
                "player-iphone-home",
                "phone",
                "The Player's Home on an iPhone: a new series, Continue Watching and On Deck",
                "الرئيسية في المشغّل على آيفون: سلسلة جديدة، وتابع المشاهدة، والدرس التالي"
              ),
              shot(
                "player-iphone-crash-question",
                "phone",
                "The Player on an iPhone after signing in: should it send crash reports to the home? Two equal buttons, neither chosen",
                "المشغّل على آيفون بعد تسجيل الدخول: هل يرسل تقارير الأعطال إلى الجهاز الرئيسي؟ زرّان متساويان، لم يُختر أيٌّ منهما"
              ),
              shot(
                "player-iphone-report",
                "phone",
                "Report a problem on an iPhone: what happened, when, and what will be sent; the screenshot box unticked",
                "الإبلاغ عن مشكلة على آيفون: ماذا حدث، ومتى، وما الذي سيُرسل؛ ومربّع لقطة الشاشة غير محدَّد"
              ),
              shot(
                "android-player-report-phone",
                "phone",
                "Report a problem on an Android phone, with what will be sent shown before Send",
                "الإبلاغ عن مشكلة على هاتف أندرويد، وما سيُرسل معروض قبل الإرسال"
              ),
              shot(
                "player-iphone-library",
                "phone",
                "A library in the Player on an iPhone",
                "مكتبة في المشغّل على آيفون"
              ),
              shot(
                "player-iphone-live",
                "phone",
                "The Live TV guide in the Player on an iPhone",
                "دليل البث المباشر في المشغّل على آيفون"
              ),
              shot(
                "player-iphone-watch",
                "phone",
                "Watching a lesson on an iPhone, with the player's controls shown",
                "مشاهدة درس على آيفون مع ظهور أزرار التحكم"
              ),
              shot(
                "android-player-home-phone",
                "phone",
                "The Player's Home on an Android phone",
                "الرئيسية في المشغّل على هاتف أندرويد"
              ),
              shot(
                "android-player-search-phone",
                "phone",
                "Search in the Player on an Android phone: sorted by relevance, narrowed to a library and a length (each filter removable), and Did you mean above the titles and transcript matches",
                "البحث في المشغّل على هاتف أندرويد: مرتّبًا حسب الأقرب صلة، ومحصورًا في مكتبة ومدة (ويمكن إزالة كل مرشّح)، و«هل تقصد» فوق العناوين ومطابقات النص المفرَّغ"
              ),
              shot(
                "android-player-search-ai-phone",
                "phone",
                "AI mode in the Player on an Android phone: the answer sentence by sentence, each citation a chip that plays its moment, and the passages read under it",
                "وضع الذكاء الاصطناعي في المشغّل على هاتف أندرويد: الإجابة جملةً جملة، وكل استشهاد شريحة تشغّل لحظته، والمقاطع المقروءة تحتها"
              ),
              shot(
                "android-player-libraries-library-phone",
                "phone",
                "A library in the Player on an Android phone",
                "مكتبة في المشغّل على هاتف أندرويد"
              ),
              shot(
                "android-player-picker-phone",
                "phone",
                "Choosing a home in the Player on an Android phone",
                "اختيار الجهاز الرئيسي في المشغّل على هاتف أندرويد"
              ),
              shot(
                "android-player-code-phone",
                "phone",
                "Signing in with a code in the Player on an Android phone: the code and its QR code",
                "تسجيل الدخول برمز في المشغّل على هاتف أندرويد: الرمز ورمز QR الخاص به"
              ),
            ],
          },
          {
            shots: [
              shot(
                "player-ipad-home",
                "wide",
                "The Player's Home on an iPad, with its sidebar",
                "الرئيسية في المشغّل على آيباد مع الشريط الجانبي"
              ),
              shot(
                "android-player-layout-book-foldable",
                "wide",
                "The Player on a foldable held like a book: the libraries beside a library's page",
                "المشغّل على جهاز قابل للطي ممسوك كالكتاب: المكتبات بجانب صفحة مكتبة"
              ),
              shot(
                "android-player-home-tablet",
                "wide",
                "The Player's Home on an Android tablet, with the navigation rail",
                "الرئيسية في المشغّل على جهاز أندرويد لوحي مع شريط التنقل الجانبي"
              ),
              shot(
                "player-mac-profile-en",
                "wide",
                "The Mac Player's Profile, in English: history, favorites, playlists, Approve a TV or device, the theme",
                "الملف الشخصي في مشغّل الماك، بالإنجليزية: السجل والمفضلة وقوائم التشغيل والموافقة على تلفاز أو جهاز والمظهر"
              ),
              shot(
                "player-mac-playback-ar",
                "wide",
                "The Mac Player in Arabic, with its Playback menu open",
                "مشغّل الماك بالعربية وقائمة التشغيل مفتوحة"
              ),
            ],
          },
          {
            shots: [
              shot(
                "desktop-player-home",
                "wide",
                "The Player's Home on Windows and Linux: the rail, a new series, Continue Watching and On Deck",
                "الرئيسية في المشغّل على ويندوز ولينكس: الشريط الجانبي وسلسلة جديدة وتابع المشاهدة والدرس التالي"
              ),
              shot(
                "desktop-player-video",
                "wide",
                "A video's page in the Player on Windows and Linux: resume, play from the start, favorite, chapters",
                "صفحة مقطع في المشغّل على ويندوز ولينكس: المتابعة والتشغيل من البداية والمفضلة والفصول"
              ),
              shot(
                "desktop-player-live",
                "wide",
                "Live TV's Now in the Player on Windows and Linux: three channels and what is on",
                "قسم الآن في البث المباشر في المشغّل على ويندوز ولينكس: ثلاث قنوات وما يُعرض عليها"
              ),
              shot(
                "desktop-player-playback",
                "wide",
                "Profile → Playback in the Player on Windows and Linux: the subtitle language, size and colour, the audio language, the quality, and the Video engine",
                "الملف الشخصي ← التشغيل في المشغّل على ويندوز ولينكس: لغة الترجمة وحجمها ولونها، ولغة الصوت، والجودة، ومحرّك الفيديو"
              ),
              shot(
                "desktop-player-subtitles",
                "wide",
                "The Subtitles menu over a file the Player on Windows and Linux plays as it is: the home's sidecar, then the file's own tracks, a Blu-ray picture track among them",
                "قائمة الترجمة فوق ملف يشغّله المشغّل على ويندوز ولينكس كما هو: ملف الترجمة من الجهاز الرئيسي، ثم مسارات الملف نفسه، ومنها مسار صورة من Blu-ray"
              ),
            ],
          },
          { p: SHOTS_NOTE },
        ],
      },
    ],
  },

  {
    slug: "remote",
    title: t("Maktaba Remote", "الإدارة عن بُعد"),
    card: t(
      "Run the home from a phone: what needs attention, the queue, libraries, machines and updates.",
      "أدِر الجهاز الرئيسي من هاتفك: ما يحتاج إلى انتباه، والطابور، والمكتبات، والأجهزة، والتحديثات."
    ),
    lead: t(
      "Maktaba Remote runs the home from a phone: what needs attention, the processing queue, the libraries, the machines, the updates and the home's own state.",
      "تطبيق الإدارة عن بُعد، واسمه بالإنجليزية Maktaba Remote، يدير الجهاز الرئيسي من الهاتف: ما يحتاج إلى انتباه، وطابور المعالجة، والمكتبات، والأجهزة، والتحديثات، وحالة الجهاز الرئيسي نفسه."
    ),
    sections: [
      {
        h: t("Who it is for", "لمن هذا التطبيق"),
        blocks: [
          {
            p: t(
              "The home's admins. The home answers the Remote's calls only for an admin (anyone else gets a 403), and a person who is not an admin sees **For the home's admins** after signing in. To watch, use Maktaba Player.",
              "لمدراء الجهاز الرئيسي. فلا يجيب الجهاز الرئيسي طلبات هذا التطبيق إلا لمدير (ويتلقى غيره الرمز 403)، ومن ليس مديرًا يرى بعد تسجيل الدخول عبارة **لمدراء الجهاز الرئيسي**. وللمشاهدة استعمل المشغّل."
            ),
          },
        ],
      },
      {
        h: t("What it does", "ماذا يفعل"),
        blocks: [
          {
            ul: [
              t(
                "**Needs attention**: the failures, grouped by cause, with **Retry** for a group and **Retry all**.",
                "**ما يحتاج إلى انتباه**: الإخفاقات مجمّعة حسب السبب، مع **إعادة المحاولة** للمجموعة و**إعادة محاولة الكل**."
              ),
              t(
                "**Queue**: every processing stage with the jobs waiting and running, the jobs running now and for how long; pause or resume one stage or all of them.",
                "**الطابور**: كل مرحلة معالجة بما ينتظر فيها وما يعمل، والمهام الجارية الآن ومدة كل منها؛ وإيقاف مرحلة واحدة أو كل المراحل مؤقتًا واستئنافها."
              ),
              t(
                "**Libraries**: scan a library for new files.",
                "**المكتبات**: فحص مكتبة بحثًا عن ملفات جديدة."
              ),
              t(
                "**Machines**: let machines ask to join, approve one with the six-digit code it shows, turn one down or revoke one; on Android, drain a machine so it takes no new work.",
                "**الأجهزة**: السماح للأجهزة بطلب الانضمام، والموافقة على جهاز بالرمز المكوّن من ست خانات الذي يعرضه، أو رفضه أو إلغاء اعتماده؛ وعلى أندرويد إنهاء عمل جهاز دون أن يأخذ عملًا جديدًا."
              ),
              t(
                "**Home**: its name, release, queue state and the machines online, with **Updates** (the plan, what holds it, blocked releases and the run under way) and **Processes** (the supervised processes and their recent events).",
                "**الجهاز الرئيسي**: اسمه وإصداره وحالة الطابور والأجهزة المتصلة، ومعها صفحة **التحديثات** (الخطة وما يوقفها والإصدارات المحظورة والتحديث الجاري) وصفحة **العمليات** (العمليات الخاضعة للمراقبة وأحداثها الأخيرة)."
              ),
              t(
                "**Word review**, from **Needs attention**: the words the home doubts in its transcripts, one at a time. Hear the clip, then accept the word, correct it, mark it as a name, add it to the dictionary or skip it, and undo; the swipes follow the language's direction.",
                "**مراجعة الكلمات**، من **ما يحتاج إلى انتباه**: الكلمات التي يشكّ فيها الجهاز الرئيسي في نصوصه المفرَّغة، كلمةً كلمة. استمع إلى المقطع، ثم اقبل الكلمة أو صحّحها أو علّمها اسمًا أو أضفها إلى القاموس أو تخطَّها، ويمكنك التراجع؛ واتجاه السحب يتبع اتجاه اللغة."
              ),
              t(
                "**Diagnostics** (iPhone, on the **Home** tab; Android, in the account menu), through the same routes as the web's admin pages: **Errors** (what keeps failing, grouped, with its last 14 days; a group's chart and recent lines, **Mark seen**, **Resolve** and **Mute**), **Logs** (search by words, level and time; a reference from someone's error screen opens **Follow a request**, every line of that request in time order), **Dashboards** (Overview and Storage, read only; with several machines the Overview shows totals across them and the five most in need of attention, a machine that is offline first and marked **Offline**, each machine by its name from the Machines page, and opens any one machine on its own) and **Problem reports** (people's reports: the device, what they wrote and one timeline of the app's and the home's lines; set a status and write back).",
                "**التشخيص** (آيفون، في تبويب **الجهاز الرئيسي**؛ وأندرويد، في قائمة الحساب)، عبر مسارات صفحات الإدارة في الويب نفسها: **الأخطاء** (ما يتكرر فشله، مجمّعًا، بأيامه الأربعة عشر الأخيرة؛ ومخطط المجموعة وأسطرها الأخيرة، و**التعليم كمرئي** و**الحل** و**الكتم**)، و**السجلات** (البحث بالكلمات والمستوى والوقت؛ والمرجع من شاشة خطأ لدى شخص ما يفتح **تتبّع طلب**، أي كل أسطر ذلك الطلب بترتيبها الزمني)، و**لوحات المتابعة** (النظرة العامة والتخزين، للقراءة فقط؛ ومع عدة أجهزة تعرض النظرة العامة المجاميع عبرها والأجهزة الخمسة الأحوج إلى الانتباه، والجهاز غير المتصل أولاً معلَّمًا **غير متصل**، وكل جهاز باسمه في صفحة أجهزة الخادم، وتفتح أي جهاز وحده)، و**بلاغات المشكلات** (بلاغات الناس: الجهاز وما كتبوه وخط زمني واحد لأسطر التطبيق والجهاز الرئيسي؛ وتعيين الحالة والرد)."
              ),
              t(
                "**Recovery** (iPhone, on the **Home** tab; Android, in the account menu): the home's recovery page, in the app. The supervisor answers it with the database or the API down, and the app signs in with a recovery pass it keeps while the API is up. It shows each part's state, restarts and last error, the warnings and errors of the last minutes and the free disk space; an admin can restart a part or everything, start or leave **safe mode**, go back to the previous version, and **restore a backup**: choose one of the home's backups, with when it was taken and its size, and confirm twice, as the web page asks; the home then restarts to put it back. **Download diagnostics** fetches the same bundle as the web page (the last two hours of logs, the state and the supervisor's own files) and hands it to the share sheet on the iPhone, or saves it where you choose on Android; the app keeps no copy. Anyone but an admin is told only admins can open it.",
                "**الاستعادة** (آيفون، في تبويب **الجهاز الرئيسي**؛ وأندرويد، في قائمة الحساب): صفحة الاستعادة في الجهاز الرئيسي، داخل التطبيق. يجيب عنها المشرف حتى حين تتوقف قاعدة البيانات أو الواجهة البرمجية، ويسجّل التطبيق الدخول إليها بتصريح استعادة يحفظه ما دامت الواجهة البرمجية تعمل. وتعرض حالة كل جزء ومرات إعادة تشغيله وآخر خطأ فيه، والتحذيرات والأخطاء في الدقائق الأخيرة، والمساحة الحرة على القرص؛ ويستطيع المدير إعادة تشغيل جزء أو الكل، والدخول إلى **الوضع الآمن** أو الخروج منه، والرجوع إلى الإصدار السابق، و**استعادة نسخة احتياطية**: يختار إحدى النسخ الاحتياطية في الجهاز الرئيسي، بتاريخ أخذها وحجمها، ثم يؤكد مرتين كما تطلب صفحة الويب؛ فيُعاد تشغيل الجهاز الرئيسي لإرجاعها. ويجلب **تنزيل ملف التشخيص** الحزمة نفسها التي تنزّلها صفحة الويب (سجلات آخر ساعتين والحالة وملفات المشرف نفسه)، ويسلّمها إلى ورقة المشاركة على آيفون، أو يحفظها حيث تختار على أندرويد؛ ولا يحتفظ التطبيق بنسخة منها. ومن ليس مديرًا يُقال له إن فتحها للمدراء فقط."
              ),
              t(
                "**The status strip**: what is down on the home, at the top of every screen. For an admin, **Details** on the home restarting, its database or safe mode opens **Recovery**.",
                "**شريط الحالة**: ما توقف في الجهاز الرئيسي، أعلى كل شاشة. وللمدير، يفتح **التفاصيل** في سطر إعادة تشغيل الجهاز الرئيسي أو قاعدة بياناته أو الوضع الآمن صفحةَ **الاستعادة**."
              ),
              t(
                "**Approve a TV or device** on every screen, and a banner with **Enter code** while a TV waits to sign in.",
                "زر **الموافقة على تلفاز أو جهاز** في كل شاشة، وشريط فيه **أدخل الرمز** ما دام تلفاز ينتظر تسجيل الدخول."
              ),
            ],
          },
        ],
      },
      {
        h: t("Platforms and how to get it", "المنصات وطريقة الحصول عليه"),
        blocks: [
          {
            table: {
              head: [t("Platform", "المنصة"), t("How to get it", "طريقة الحصول عليه")],
              rows: [
                [
                  t("iPhone and iPad (one app)", "آيفون وآيباد (تطبيق واحد)"),
                  t("TestFlight", "‏TestFlight"),
                ],
                [
                  t(
                    "Android phones, foldables and tablets (Android 8 or later)",
                    "هواتف أندرويد وأجهزته القابلة للطي واللوحية (أندرويد 8 أو أحدث)"
                  ),
                  t("Google Play internal testing", "الاختبار الداخلي في Google Play"),
                ],
              ],
            },
          },
          {
            p: t(
              "On an iPad the same app shows a sidebar, and on a wide screen a stage's page beside the queue. There is no Remote for the Mac: on a computer, the web app does all of this and more.",
              "وعلى آيباد يعرض التطبيق نفسه شريطًا جانبيًا، وعلى الشاشة العريضة صفحة المرحلة بجانب قائمة الانتظار. ولا توجد نسخة للماك: فعلى الحاسوب يؤدي تطبيق الويب هذا كله وأكثر."
            ),
          },
        ],
      },
      { h: t("Signing in", "تسجيل الدخول"), blocks: SIGN_IN },
      {
        h: t("Screenshots", "لقطات الشاشة"),
        blocks: [
          {
            shots: [
              shot(
                "remote-iphone-queue-en",
                "phone",
                "The Remote's Queue on an iPhone, in English: three jobs running now, then the stages",
                "الطابور في تطبيق الإدارة عن بُعد على آيفون، بالإنجليزية: ثلاث مهام جارية ثم المراحل"
              ),
              shot(
                "remote-iphone-updates",
                "phone",
                "The Remote's Updates page on an iPhone: a TV held on an older release, a blocked release, this home's release",
                "صفحة التحديثات في تطبيق الإدارة عن بُعد على آيفون: تلفاز باقٍ على إصدار أقدم، وإصدار محظور، وإصدار هذا الجهاز الرئيسي"
              ),
              shot(
                "remote-iphone-errors",
                "phone",
                "The Remote's Errors on an iPhone: two error groups with their counts and last 14 days, made-up data",
                "الأخطاء في تطبيق الإدارة عن بُعد على آيفون: مجموعتا أخطاء بأعدادهما وأيامهما الأربعة عشر الأخيرة، على بيانات مختلَقة"
              ),
              shot(
                "remote-iphone-logs-en",
                "phone",
                "The Remote's Logs on an iPhone: three lines of the last 24 hours, two of one request",
                "السجلات في تطبيق الإدارة عن بُعد على آيفون: ثلاثة أسطر من آخر 24 ساعة، اثنان منها لطلب واحد"
              ),
              shot(
                "remote-iphone-dashboards",
                "phone",
                "The Remote's Overview dashboard on an iPhone: the components up and the errors per hour",
                "لوحة النظرة العامة في تطبيق الإدارة عن بُعد على آيفون: المكوّنات العاملة والأخطاء في الساعة"
              ),
              shot(
                "remote-iphone-recovery",
                "phone",
                "The Remote's Recovery on an iPhone, in safe mode: the database stopped and the service restarting, made-up data",
                "الاستعادة في تطبيق الإدارة عن بُعد على آيفون، في الوضع الآمن: قاعدة البيانات متوقفة والخدمة يُعاد تشغيلها، على بيانات مختلَقة"
              ),
              shot(
                "remote-iphone-recovery-restore",
                "phone",
                "The Remote's Recovery on an iPhone: choosing one of three backups to restore, with when each was taken and its size, made-up data",
                "الاستعادة في تطبيق الإدارة عن بُعد على آيفون: اختيار إحدى ثلاث نسخ احتياطية لاستعادتها، بتاريخ أخذ كل منها وحجمها، على بيانات مختلَقة"
              ),
              shot(
                "android-remote-errors",
                "phone",
                "The Remote's Errors on an Android phone: two error groups with their last 14 days, made-up data",
                "الأخطاء في تطبيق الإدارة عن بُعد على هاتف أندرويد: مجموعتا أخطاء بأيامهما الأربعة عشر الأخيرة، على بيانات مختلَقة"
              ),
              shot(
                "android-remote-dashboards",
                "phone",
                "The Remote's Overview dashboard on an Android phone: errors per hour and the components up over 24 hours",
                "لوحة النظرة العامة في تطبيق الإدارة عن بُعد على هاتف أندرويد: الأخطاء في الساعة والمكوّنات العاملة خلال 24 ساعة"
              ),
              shot(
                "android-remote-recovery",
                "phone",
                "The Remote's Recovery on an Android phone, in safe mode: the database stopped, each part's last error and Restart, made-up data",
                "الاستعادة في تطبيق الإدارة عن بُعد على هاتف أندرويد، في الوضع الآمن: قاعدة البيانات متوقفة، وآخر خطأ لكل جزء وزر إعادة التشغيل، على بيانات مختلَقة"
              ),
              shot(
                "android-remote-recovery-restore",
                "phone",
                "The Remote's Recovery on an Android phone: choosing one of three backups to restore, with when each was taken and its size, made-up data",
                "الاستعادة في تطبيق الإدارة عن بُعد على هاتف أندرويد: اختيار إحدى ثلاث نسخ احتياطية لاستعادتها، بتاريخ أخذ كل منها وحجمها، على بيانات مختلَقة"
              ),
              shot(
                "android-remote-attention",
                "phone",
                "The Remote's Needs attention on an Android phone: each kind of problem with its count, the step it stopped at and Retry, and one that settings fix",
                "ما يحتاج إلى انتباه في تطبيق الإدارة عن بُعد على هاتف أندرويد: كل نوع من المشكلات بعدده، والمرحلة التي توقف عندها، وزر إعادة المحاولة، ومشكلة تُصلحها الإعدادات"
              ),
            ],
          },
          { p: SHOTS_NOTE },
        ],
      },
    ],
  },

  {
    slug: "tv",
    title: t("Maktaba TV", "تطبيق التلفاز"),
    card: t(
      "The home's libraries and Live TV on the television, driven with the remote.",
      "مكتبات الجهاز الرئيسي وبثه المباشر على التلفاز، بالتحكم من جهاز التحكم."
    ),
    lead: t(
      "Maktaba TV is the ten-foot app: the home's libraries and its Live TV channels on the television, driven with the remote's arrows and its centre button.",
      "تطبيق التلفاز، واسمه بالإنجليزية Maktaba TV، مصمَّم للمشاهدة من بعيد: مكتبات الجهاز الرئيسي وقنوات بثه المباشر على شاشة التلفاز، بالتحكم من أسهم جهاز التحكم وزره الأوسط."
    ),
    sections: [
      {
        h: t("Who it is for", "لمن هذا التطبيق"),
        blocks: [
          {
            p: t(
              "Everyone in the room. The TV signs in as one person, approved from a phone or a computer, and shows what that person may see.",
              "لكل من في الغرفة. يُسجَّل دخول التلفاز باسم شخص واحد بموافقة من هاتف أو حاسوب، ويعرض ما يحق لذلك الشخص رؤيته."
            ),
          },
        ],
      },
      {
        h: t("What it does", "ماذا يفعل"),
        blocks: [
          {
            ul: [
              t(
                "**Signing in** on Android TV, Google TV and Fire TV: the TV opens on a code from Maktaba Cloud and its QR code. On a phone signed in to the home, **Approve a TV or device** takes the code, from any network: the TV does not need to be at home. The homes on the TV's network and a typed address are beside it. A TV signed in by a cloud code watches as the person who approved it, and never runs the home.",
                "**تسجيل الدخول** على أندرويد تي في وجوجل تي في وفاير تي في: يفتح التلفاز على رمز من Maktaba Cloud ورمز QR الخاص به. وعلى هاتف مسجَّل الدخول إلى الجهاز الرئيسي، يأخذ **الموافقة على تلفاز أو جهاز** الرمز من أي شبكة: لا يلزم أن يكون التلفاز في المنزل. وبجانبه الأجهزة الرئيسية على شبكة التلفاز وعنوان يُكتب. والتلفاز الذي سُجّل دخوله برمز سحابي يشاهد باسم من وافق عليه، ولا يدير الجهاز الرئيسي أبدًا."
              ),
              t(
                "**Home**: the home's rows, continue watching first.",
                "**الرئيسية**: صفوف الجهاز الرئيسي، وأولها تابع المشاهدة."
              ),
              t(
                "**Libraries**: each library has five tabs, **Recommended**, **Library** (videos or series, sorted and filtered), **Collections**, **Playlists** and **Categories**, and **Play** and **Shuffle** in its header. The tab chosen last is kept for each library. Series, seasons, collections and playlists each have a page that plays them in order or shuffled.",
                "**المكتبات**: لكل مكتبة خمسة تبويبات، **المقترحات** و**المكتبة** (المقاطع أو السلاسل، مرتبةً ومصفّاة) و**المجموعات** و**قوائم التشغيل** و**الفئات**، وفي رأسها زرّا **تشغيل** و**تشغيل عشوائي**. ويُحفظ آخر تبويب اختير لكل مكتبة. ولكل سلسلة وموسم ومجموعة وقائمة تشغيل صفحة تشغّلها بالترتيب أو عشوائيًا."
              ),
              t(
                "**The play queue**: Home starts with **Continue your queue**; while watching, **Previous**, **Next** and **Shuffle again**, and an Up next card that counts down 10 seconds. On Android TV a card's menu has **Play next**, **Add to queue**, **Add to playlist** and **Go to series**.",
                "**قائمة الانتظار**: تبدأ الرئيسية بـ**تابع قائمة الانتظار**؛ وأثناء المشاهدة **السابق** و**التالي** و**إعادة الخلط**، وبطاقة «التالي» بعدّ تنازلي من 10 ثوانٍ. وعلى أندرويد تي في في قائمة البطاقة **شغّل تاليًا** و**أضف إلى قائمة الانتظار** و**أضف إلى قائمة تشغيل** و**اذهب إلى السلسلة**."
              ),
              t(
                "**Search**: titles and what is said in the videos. On Android TV, Google TV and Fire TV the suggestions follow the typing, each saying what it is (a video's title opens it); the keyboard's Search key runs the words. Above the results, rows the remote moves between: **Did you mean** when a search finds few videos, **Sort by** relevance, newest or most matches, and **Filters**, a row of chips per library, language, speaker, year and length with their counts; the filters in use come off with OK. A transcript result plays from that moment.",
                "**البحث**: في العناوين وفيما قيل في المقاطع. وعلى أندرويد تي في وجوجل تي في وفاير تي في تتبع الاقتراحات الكتابة، ويبيّن كلٌّ منها نوعه (وعنوان المقطع يفتحه)؛ ويشغّل مفتاح البحث في لوحة المفاتيح الكلمات. وفوق النتائج صفوف يتنقّل بينها جهاز التحكم: **هل تقصد** حين يجد البحث مقاطع قليلة، و**الترتيب حسب** الأقرب صلة أو الأحدث أو الأكثر مطابقات، و**التصفية**، وفيها صف شرائح لكلٍّ من المكتبة واللغة والمتحدث والسنة والمدة بأعدادها؛ ويُزال المرشّح المستخدم بزر الموافقة. ونتيجة النص المفرَّغ تشغّل المقطع من تلك اللحظة."
              ),
              t(
                "**AI mode** on Android TV, Google TV and Fire TV: a second tab beside **Results**, reached with the remote. It answers a question from the library's passages: the passages first, as a row, then each sentence with a row of its citations; OK on one plays the video from that moment. A follow-up is asked from the field under the answer.",
                "**وضع الذكاء الاصطناعي** على أندرويد تي في وجوجل تي في وفاير تي في: تبويب ثانٍ بجانب **النتائج**، يُبلغ بجهاز التحكم. يجيب عن سؤال من مقاطع المكتبة: المقاطع أولًا في صف، ثم كل جملة ومعها صف استشهاداتها؛ وزر الموافقة على أحدها يشغّل المقطع من تلك اللحظة. ويُطرح السؤال التالي من الحقل تحت الإجابة."
              ),
              t(
                "**Search on Apple TV**: the home's search of titles and transcripts, with the remote. The suggestions under the keyboard say what each one is, and a video's title opens it; **Search for** runs what was typed. Over the results: **Did you mean**, the order (relevance, newest or most matches) and **Filters**, the counts of the videos found by library, language, speaker, year and length, several combined; the filters in use are each removable, or cleared together.",
                "**البحث على آبل تي في**: بحث الجهاز الرئيسي في العناوين والنصوص المفرَّغة، بجهاز التحكم. تبيّن الاقتراحات تحت لوحة المفاتيح نوع كلٍّ منها، وعنوان المقطع يفتحه؛ و**البحث عن** يشغّل ما كُتب. وفوق النتائج: **هل تقصد**، والترتيب (الأقرب صلة أو الأحدث أو الأكثر مطابقات)، و**التصفية** بأعداد المقاطع التي وُجدت حسب المكتبة واللغة والمتحدث والسنة والمدة، يُجمع بين أكثر من واحد منها؛ ويُزال كل مرشّح مستخدم وحده أو تُزال كلها معًا."
              ),
              t(
                "**Subtitle font on Apple TV, Android TV, Google TV, Fire TV, Samsung and LG**: the app's settings can add guessed vowel marks to Arabic subtitles; Quran verses the home recognises are left without them.",
                "**خط الترجمة على آبل تي في وأندرويد تي في وجوجل تي في وفاير تي في وسامسونج وإل جي**: يمكن أن تضيف إعدادات التطبيق تشكيلًا آليًا إلى الترجمة العربية؛ والآيات التي يتعرّف عليها الجهاز الرئيسي تبقى بلا تشكيل مضاف."
              ),
              t(
                "**AI mode on Apple TV**: Search's second tab, chosen with the remote. Type a question and choose **Ask**: the home's language model answers from the passages of your libraries, the sources first as a row of cards, then each sentence with its citations; a citation or a source plays the video from that moment. **Ask as a follow-up** asks what is typed next in the same conversation. While other questions are answered first, the place in line shows. A home without a language model, with AI mode turned off, or too old to have it, says so in the tab.",
                "**وضع الذكاء الاصطناعي على آبل تي في**: التبويب الثاني في البحث، يُختار بجهاز التحكم. اكتب سؤالًا واختر **اسأل**: يجيب نموذج اللغة في الجهاز الرئيسي من مقاطع مكتباتك، المصادر أولًا في صف من البطاقات، ثم كل جملة باستشهاداتها؛ والاستشهاد أو المصدر يشغّل المقطع من تلك اللحظة. و**سؤال متابعة** يسأل ما يُكتب بعدها في المحادثة نفسها. وما دامت أسئلة أخرى يُجاب عنها أولًا، يظهر الدور في الانتظار. والجهاز الرئيسي الذي لا نموذج لغة فيه، أو أُوقف فيه هذا الوضع، أو الأقدم من أن يكون فيه، يقول ذلك في التبويب."
              ),
              t(
                "**Search on Samsung, LG and Roku**: it suggests as you type, under the on-screen keyboard, saying what each suggestion is: an earlier search, a word the videos say, a video's title (which opens it) or a speaker. A search that finds few videos offers **Did you mean**, one press away. The results sort by relevance, newest or most matches, and **Filters** counts the videos found by library, language, speaker, year and length and narrows the search to the ones chosen, several together; each one in use comes off with another press, or all of them with **Clear all filters**.",
                "**البحث على Samsung وLG وروكو**: يقترح أثناء الكتابة، تحت لوحة المفاتيح على الشاشة، ويبيّن نوع كل اقتراح: بحث سابق، أو كلمة تقولها المقاطع، أو عنوان مقطع (يفتحه)، أو متحدث. وإذا وجد البحث مقاطع قليلة عرض **هل تقصد** على بُعد ضغطة واحدة. وتُرتَّب النتائج حسب الأقرب صلة أو الأحدث أو الأكثر مطابقات، ويعدّ زر **التصفية** المقاطع التي وُجدت حسب المكتبة واللغة والمتحدث والسنة والمدة، ويحصر البحث فيما تختاره منها، عدةً معًا؛ ويُزال كل مرشّح مستخدم بضغطة أخرى، أو تُزال كلها بـ**إزالة كل عوامل التصفية**."
              ),
              t(
                "**AI mode on Roku**: a second tab beside **Results** at the top of Search, reached with Up from the results. Opening it with words typed asks the home's language model, and **Ask** asks again with new words as a follow-up to the earlier questions; **New topic** starts afresh. The answer cites its passages by number, and the passages are listed under it: choose one to play the video from that moment. When the passages do not answer the question it says so and keeps them listed. If the home has no language model set up, AI mode is turned off, or the home is busy with other questions, the tab says so. Roku reads the answer once the home has finished writing it, so it appears whole rather than sentence by sentence. Developers: [AI mode](/contributing/ai-mode/).",
                "**وضع الذكاء الاصطناعي على روكو**: تبويب ثانٍ بجانب **النتائج** أعلى صفحة البحث، تصل إليه بزر الأعلى من النتائج. فتحُه بعد كتابة كلمات يسأل نموذج اللغة في الجهاز الرئيسي، و**اسأل** يسأل من جديد بكلمات جديدة سؤالًا تاليًا للأسئلة السابقة؛ و**موضوع جديد** يبدأ من جديد. تستشهد الإجابة بمقاطعها بأرقامها، والمقاطع مسرودة تحتها: اختر أحدها ليُشغَّل الفيديو من تلك اللحظة. وإذا لم تُجب المقاطع عن السؤال قالت ذلك وأبقتها مسرودة. وإن لم يُعدّ نموذج لغة في الجهاز الرئيسي، أو أُوقف وضع الذكاء الاصطناعي، أو كان الجهاز الرئيسي مشغولًا بأسئلة أخرى، قال التبويب ذلك. ويقرأ روكو الإجابة حين ينتهي الجهاز الرئيسي من كتابتها، فتظهر كاملة لا جملةً جملة. للمطوّرين: [وضع الذكاء الاصطناعي](/contributing/ai-mode/)."
              ),
              t(
                "**Across languages on Android TV, Google TV, Fire TV and Roku**: a search also looks for its translation into the library's other language, an English search in Arabic and an Arabic one in English, and a quiet line above the results names it: **Also searched**. Matches of the words typed come first.",
                "**عبر اللغتين على أندرويد تي في وجوجل تي في وفاير تي في وروكو**: يبحث البحث أيضًا بترجمته إلى لغة المكتبة الأخرى، فالبحث بالإنجليزية يبحث بالعربية والبحث بالعربية يبحث بالإنجليزية، ويذكرها سطر هادئ فوق النتائج: **بحثنا أيضًا عن**. وتأتي مطابقات الكلمات المكتوبة أولًا."
              ),
              t(
                "**Live TV**, when the person may watch a channel: **Now**, with every channel and what is on, and the **Guide**; choose a channel to watch it live. On an Apple TV a later programme in the guide has **Open video** and **Open series**.",
                "**البث المباشر** حين يُسمح للشخص بمشاهدة قناة: قسم **الآن** بكل قناة وما يُعرض عليها، و**الدليل**؛ اختر قناة لتشاهدها مباشرة. وعلى آبل تي في للبرنامج اللاحق في الدليل **افتح الفيديو** و**افتح السلسلة**."
              ),
              t(
                "**Settings** on Apple TV, **Account** on Android TV: who is signed in, switch home, sign out.",
                "**الإعدادات** على آبل تي في و**الحساب** على أندرويد تي في: من سجّل الدخول، وتبديل الجهاز الرئيسي، وتسجيل الخروج."
              ),
              t(
                "Videos play in the system's player, with scrubbing and the choice of audio and subtitles.",
                "تُشغَّل المقاطع في مشغّل النظام، مع التنقل في المقطع واختيار الصوت والترجمة."
              ),
              t(
                "**Crash reports and Report a problem** (Apple TV and Android TV): the TV asks once after signing in whether to send crash reports to the home, off until you say yes; **Settings** (Account on Android TV) keeps the switch, **Report a problem** (a category and Send are enough with the remote; the log it sends can be read first) and **My reports**.",
                "**تقارير الأعطال والإبلاغ عن مشكلة** (آبل تي في وأندرويد تي في): يسأل التلفاز مرة واحدة بعد تسجيل الدخول هل يرسل تقارير الأعطال إلى الجهاز الرئيسي، وتبقى متوقفة حتى توافق؛ وفي **الإعدادات** (و**الحساب** على أندرويد تي في) مفتاحها، و**الإبلاغ عن مشكلة** (تكفي الفئة وزر الإرسال بجهاز التحكم؛ ويمكن قراءة السجل الذي سيُرسل أولًا)، و**بلاغاتي**."
              ),
            ],
          },
        ],
      },
      {
        h: t("Platforms and how to get it", "المنصات وطريقة الحصول عليه"),
        blocks: [
          {
            table: {
              head: [t("Platform", "المنصة"), t("How to get it", "طريقة الحصول عليه")],
              rows: [
                [
                  t("Apple TV (tvOS 27)", "آبل تي في (tvOS 27)"),
                  t(
                    "TestFlight, installed from the Apple TV's App Store and signed in with the tester's Apple ID",
                    "تطبيق TestFlight، يُثبَّت من متجر آبل تي في ويُسجَّل الدخول فيه بمعرّف آبل الخاص بالمختبِر"
                  ),
                ],
                [
                  t(
                    "Android TV and Google TV (Android 9 or later)",
                    "أندرويد تي في وجوجل تي في (أندرويد 9 أو أحدث)"
                  ),
                  t(
                    `Google Play internal testing, or install \`maktaba-tv-<version>.apk\` by hand when the [latest release](${RELEASES}) carries it (only signed builds are attached)`,
                    `الاختبار الداخلي في Google Play، أو تثبيت \`maktaba-tv-<version>.apk\` يدويًا حين يتضمنه [أحدث إصدار](${RELEASES}) (ولا يُرفق إلا الإصدار الموقَّع)`
                  ),
                ],
                [
                  t(
                    "Fire TV (Fire OS 7 or later: Fire TV sticks, the Cube, Fire TV Edition sets)",
                    "فاير تي في (‏Fire OS 7 أو أحدث: عصيّ فاير تي في، وCube، وأجهزة التلفاز بإصدار Fire TV)"
                  ),
                  t(
                    `Amazon's Live App Testing, from the Appstore on the Fire TV, or install \`maktaba-tv-<version>-amazon.apk\` by hand when the [latest release](${RELEASES}) carries it. The Fire TV build carries no Google Play code, names itself \`firetv\` to the home, and tells it which formats, HDR and surround sound the Fire TV and its screen play`,
                    `اختبار التطبيق المباشر من أمازون، من متجر التطبيقات على فاير تي في، أو تثبيت \`maktaba-tv-<version>-amazon.apk\` يدويًا حين يتضمنه [أحدث إصدار](${RELEASES}). لا يحمل إصدار فاير تي في أي شيفرة من Google Play، ويعرّف نفسه للجهاز الرئيسي باسم \`firetv\`، ويخبره بالصيغ والـHDR والصوت المحيطي التي يشغّلها الجهاز وشاشته`
                  ),
                ],
                [
                  t(
                    "LG TVs (webOS 5, from 2020, or later)",
                    "تلفزيونات LG ‏(webOS 5، من 2020، أو أحدث)"
                  ),
                  t(
                    `the LG Content Store once it lists Maktaba; until then \`maktaba-webos-<version>.ipk\` from a [release](${RELEASES}) that carries one, installed on a TV in Developer Mode with \`ares-install\``,
                    `متجر LG Content Store حين يُدرج مكتبة؛ وحتى ذلك الحين ملف \`maktaba-webos-<version>.ipk\` من [إصدار](${RELEASES}) يتضمنه، يُثبَّت على تلفاز في وضع المطوّر بالأمر \`ares-install\``
                  ),
                ],
                [
                  t(
                    "Samsung TVs from 2020 (Tizen 5.5 or later)",
                    "تلفزيونات سامسونج من 2020 (Tizen 5.5 أو أحدث)"
                  ),
                  t(
                    "Samsung's app store (Apps on the TV), once Samsung approves it: in the United States first, then in further countries, the Gulf included, after Samsung's partner approval",
                    "متجر تطبيقات سامسونج (التطبيقات على التلفاز) بعد موافقة سامسونج: في الولايات المتحدة أولًا، ثم في بلدان أخرى منها الخليج بعد موافقة سامسونج على الشراكة"
                  ),
                ],
                [
                  t(
                    "Roku (Roku OS, every current Roku)",
                    "روكو (نظام Roku OS، كل أجهزة روكو الحالية)"
                  ),
                  t(
                    `Not in Roku's store yet. A Roku in developer mode installs the channel from its developer page: the \`maktaba-roku-<version>.zip\` a release carries when the channel changed, or one built from [\`apps/tv/roku/\`](${SRC}/apps/tv/roku) (\`node tools/build.mjs\`). The channel is in English and Arabic, the whole of it mirrored in Arabic with the text joined and in reading order, and it opens straight to a video from a deep link. Its player tells the home what the Roku plays (HEVC and HDR where it can, AV1 by DASH), has Maktaba's own controls with scrub thumbnails and audio and subtitle choices, draws Arabic subtitles itself, joined and right to left, saves your place, and shows Up next in a queue`,
                    `ليست في متجر روكو بعد. يثبّت جهاز روكو في وضع المطوّر القناةَ من صفحة المطوّر فيه: الملف \`maktaba-roku-<version>.zip\` الذي يحمله الإصدار حين تتغيّر القناة، أو قناة مبنية من [\`apps/tv/roku/\`](${SRC}/apps/tv/roku) (\`node tools/build.mjs\`). القناة بالعربية والإنجليزية، وهي كلها معكوسة الاتجاه بالعربية والنص فيها موصول الحروف وبترتيب القراءة، وتفتح الفيديو مباشرة من رابط عميق. ومشغّلها يُخبر الجهاز الرئيسي بما يشغّله روكو (HEVC وHDR حيث يستطيع، وAV1 عبر DASH)، وله أزرار تحكم من مكتبة نفسها مع صور مصغّرة للتنقل واختيار الصوت والترجمة، ويرسم الترجمة العربية بنفسه موصولة الحروف ومن اليمين إلى اليسار، ويحفظ موضع مشاهدتك، ويُظهر «التالي» في قائمة التشغيل`
                  ),
                ],
              ],
            },
          },
        ],
      },
      {
        h: t("On an LG TV", "على تلفاز LG"),
        blocks: [
          {
            p: t(
              "The LG app is a small launcher that opens your home's own TV screens, the same ones a browser shows at `/tv/`, so they update with the home and the app itself changes rarely.",
              "تطبيق LG مشغّل صغير يفتح شاشات التلفاز الخاصة بجهازك الرئيسي، وهي نفسها التي يعرضها المتصفح في `/tv/`، فتتحدّث مع الجهاز الرئيسي ولا يتغيّر التطبيق نفسه إلا نادرًا."
            ),
          },
          {
            ul: [
              t(
                "**Sign in with a code**, the first screen: a code from Maktaba Cloud and a QR code, which work on any network. Scan it or open **maktaba.tv/tv** on a phone, or approve it in Maktaba on a phone signed in to the home (**Profile → Approve a TV or device**); the TV then opens that home, on the same network or through Maktaba's relay from anywhere. A TV signed in by this code can watch, never run the home, whoever approved it. Under the code, **Find on this network** looks for homes on the TV's network and shows that home's own code, and **More ways** takes the home's address. The last home used opens at once next time.",
                "**تسجيل الدخول برمز**، وهي الشاشة الأولى: رمز من Maktaba Cloud ورمز QR، يعملان من أي شبكة. امسحه أو افتح **maktaba.tv/tv** على الهاتف، أو وافق عليه في مكتبة على هاتف مسجّل الدخول إلى الجهاز الرئيسي (**الملف الشخصي ← الموافقة على تلفاز أو جهاز**)؛ فيفتح التلفاز ذلك الجهاز الرئيسي، على الشبكة نفسها أو عبر مُرحِّل مكتبة من أي مكان. والتلفاز الذي يدخل بهذا الرمز يشاهد ولا يدير الجهاز الرئيسي أبدًا، أيًّا كان من وافق عليه. وتحت الرمز يبحث خيار **ابحث في هذه الشبكة** عن الأجهزة الرئيسية في شبكة التلفاز ويعرض رمز الجهاز الذي اخترته، ويقبل خيار **طرق أخرى** عنوان الجهاز الرئيسي. وفي المرة التالية يُفتح آخر جهاز رئيسي استُخدم مباشرة."
              ),
              t(
                "**Playback on the TV's own player**: 4K, HDR10 and HLG, and Dolby audio passed to a soundbar, where the TV supports them. The app tells the home what this TV decodes, so the home plays a file as it is when it can and converts it only when it must. If the TV cannot play a stream, the app asks the home once more for a converted one.",
                "**التشغيل بمشغّل التلفاز نفسه**: دقة 4K وHDR10 وHLG، وتمرير صوت Dolby إلى مكبّر الصوت، حيث يدعمها التلفاز. ويخبر التطبيق الجهاز الرئيسي بما يستطيع هذا التلفاز تشغيله، فيشغّل الجهاز الملف كما هو حين يمكنه، ولا يحوّله إلا عند الحاجة. وإن تعذّر على التلفاز تشغيل البث، يطلب التطبيق من الجهاز الرئيسي مرة أخرى نسخة محوّلة."
              ),
              t(
                "**Subtitles drawn by Maktaba**: Arabic joined and right to left, above the controls, at the size chosen in the player. The audio tracks of the file are listed in **Audio**.",
                "**ترجمات ترسمها مكتبة**: العربية متصلة الحروف ومن اليمين إلى اليسار، فوق أزرار التحكم، بالحجم المختار في المشغّل. وتُعرض مسارات صوت الملف في **الصوت**."
              ),
              t(
                "**The Magic Remote**: the pointer focuses what it hovers, the arrows and OK move as on any remote, and the media keys play, pause and seek. Back goes up a screen; on Home it asks whether to leave, and **Leave** returns to the TV's launcher.",
                "**جهاز Magic Remote**: يحدّد المؤشر ما يمر فوقه، وتعمل الأسهم وزر OK كما في أي جهاز تحكم، وتشغّل مفاتيح الوسائط وتوقف وتتنقل. ويرجع زر الرجوع شاشة واحدة؛ وفي الرئيسية يسأل هل تريد المغادرة، ويعيدك **مغادرة** إلى مشغّل تطبيقات التلفاز."
              ),
              t(
                "An LG TV older than webOS 5 (2019 and before) is told it is too old, and that it can still be cast to from Maktaba on a phone if it supports Google Cast or AirPlay.",
                "ويُبلَّغ تلفاز LG الأقدم من webOS 5 (من 2019 وما قبلها) بأنه أقدم من أن يعمل عليه التطبيق، وبأنه ما زال يمكن البث إليه من مكتبة على الهاتف إن كان يدعم Google Cast أو AirPlay."
              ),
            ],
          },
          {
            p: t(
              "Developers: [The Samsung and LG launcher](/contributing/tv-launcher/) explains the bridge between the launcher and the home's TV screens, and the LG player, package and store steps.",
              "للمطوّرين: تشرح صفحة [مشغّل سامسونج وLG](/contributing/tv-launcher/) الجسر بين المشغّل وشاشات التلفاز في الجهاز الرئيسي، ومشغّل LG وحزمته وخطوات المتجر."
            ),
          },
        ],
      },
      {
        h: t("On a Samsung TV", "على تلفاز سامسونج"),
        blocks: [
          {
            p: t(
              "The Samsung app is a small launcher: it opens on a code from Maktaba Cloud, approved from a phone, which reaches the home from any network (or it finds the home by searching this network, or with the home's address), and then shows the home's own TV screens, so they update with the home and not through the store. Signing in is always by a code approved from a phone, so no password is typed on the TV or crosses the network in the clear.",
              "تطبيق سامسونج مُشغِّل صغير: يفتح على رمز من Maktaba Cloud يُوافَق عليه من الهاتف ويصل إلى الجهاز الرئيسي من أي شبكة (أو يعثر على الجهاز الرئيسي بالبحث في هذه الشبكة أو بعنوانه)، ثم يعرض شاشات التلفاز الخاصة بالجهاز الرئيسي نفسه، فتتحدّث مع الجهاز الرئيسي لا عبر المتجر. ويكون تسجيل الدخول دائمًا برمز يُوافَق عليه من الهاتف، فلا تُكتب كلمة مرور على التلفاز ولا تعبر الشبكة مكشوفة."
            ),
          },
          {
            ul: [
              t(
                "Plays with the TV's own player: 4K, HDR10 and HLG where the TV has them, and Dolby Digital and Dolby Digital Plus passed through to a soundbar or receiver that takes them. Samsung TVs have no Dolby Vision, so such a file plays as HDR10.",
                "يشغّل بمشغّل التلفاز نفسه: دقة 4K وHDR10 وHLG حيث يدعمها التلفاز، مع تمرير Dolby Digital وDolby Digital Plus إلى مكبّر الصوت أو جهاز الاستقبال الذي يقبلهما. ولا تدعم تلفزيونات سامسونج Dolby Vision، فيُشغَّل ملفها بصيغة HDR10."
              ),
              t(
                "The TV tells the home what it plays, so the home sends the file as it is when it can and converts only what the TV cannot play. If the TV still cannot play a file, it says **The TV couldn't play this. Trying a converted version…** and plays a converted one.",
                "يُعلِم التلفاز الجهاز الرئيسي بما يستطيع تشغيله، فيرسل الجهاز الرئيسي الملف كما هو متى أمكن ولا يحوّل إلا ما لا يشغّله التلفاز. وإن تعذّر على التلفاز تشغيل ملف رغم ذلك، يقول **تعذّر على التلفاز تشغيل هذا. جارٍ تجربة نسخة محوّلة…** ويشغّل نسخة محوّلة."
              ),
              t(
                "Subtitles are drawn by Maktaba, not the TV, so Arabic is joined and right to left, at the size chosen in the TV app's settings.",
                "تُرسم الترجمة بواسطة مكتبة لا بواسطة التلفاز، فتظهر العربية متصلة ومن اليمين إلى اليسار، بالحجم المختار في إعدادات تطبيق التلفاز."
              ),
              t(
                "The remote's play, pause, rewind, fast-forward and colour keys work; Back on the top screen asks before leaving the app.",
                "تعمل أزرار التشغيل والإيقاف المؤقت والترجيع والتقديم والأزرار الملوّنة في جهاز التحكم؛ ويسأل زر الرجوع في الشاشة العليا قبل مغادرة التطبيق."
              ),
              t(
                "A Samsung TV older than 2020 is told it is too old for the app, and that it can still be cast to from a phone if it supports Google Cast or AirPlay.",
                "يُخبَر تلفاز سامسونج الأقدم من 2020 بأنه أقدم من أن يعمل عليه التطبيق، وبأنه ما زال يمكن البث إليه من الهاتف إن كان يدعم Google Cast أو AirPlay."
              ),
            ],
          },
        ],
      },
      {
        h: t("Signing in", "تسجيل الدخول"),
        blocks: [
          {
            p: t(
              "**Choose your home** lists the homes this TV used and the homes on this network, and takes an address or a `maktaba://connect` link. The TV then shows a code in large letters and a QR code: scan it with a phone, or open **Approve a TV or device** in an app that is signed in and type the code. A username and password, typed with the remote, work too.",
              "تعرض شاشة **اختر جهازك الرئيسي** الأجهزة الرئيسية التي استخدمها هذا التلفاز والأجهزة الموجودة على هذه الشبكة، وتقبل عنوانًا أو رابط `maktaba://connect`. ثم يعرض التلفاز رمزًا بحروف كبيرة ورمز QR: امسحه بالهاتف، أو افتح **الموافقة على تلفاز أو جهاز** في تطبيق مسجَّل الدخول واكتب الرمز. ويمكن أيضًا استعمال اسم المستخدم وكلمة المرور بكتابتهما بجهاز التحكم."
            ),
          },
        ],
      },
      {
        h: t("Screenshots", "لقطات الشاشة"),
        blocks: [
          {
            shots: [
              shot(
                "appletv-home",
                "wide",
                "Maktaba TV's Home on an Apple TV: Continue watching",
                "الرئيسية في تطبيق التلفاز على آبل تي في: تابع المشاهدة"
              ),
              shot(
                "appletv-library-tabs-en",
                "wide",
                "A library on an Apple TV, in English: Play and Shuffle, the five tabs, and Recommended's On Deck",
                "مكتبة على آبل تي في، بالإنجليزية: تشغيل وتشغيل عشوائي والتبويبات الخمسة، والدرس التالي في المقترحات"
              ),
              shot(
                "appletv-library-collections-ar",
                "wide",
                "A library's Collections tab on an Apple TV, in Arabic: a YouTube playlist with its badge, a YouTube channel's collection and one made by hand",
                "تبويب المجموعات في مكتبة على آبل تي في، بالعربية: قائمة تشغيل من يوتيوب مع شارتها، ومجموعة قناة على يوتيوب، ومجموعة أُنشئت يدويًا"
              ),
              shot(
                "appletv-live-guide",
                "wide",
                "The Live TV guide on an Apple TV: three channels and what is on each",
                "دليل البث المباشر على آبل تي في: ثلاث قنوات وما يُعرض على كل منها"
              ),
              shot(
                "androidtv-code",
                "wide",
                "Signing in on an Android TV: the code, its QR code, and a phone that found the TV",
                "تسجيل الدخول على أندرويد تي في: الرمز ورمز QR الخاص به، وهاتف وجد التلفاز"
              ),
              shot(
                "firetv-cloud-code",
                "wide",
                "Signing in on a Fire TV: a code from Maktaba Cloud and its QR code, the homes on this network and an address beside it",
                "تسجيل الدخول على فاير تي في: رمز من Maktaba Cloud ورمز QR الخاص به، وبجانبهما الأجهزة الرئيسية على هذه الشبكة وعنوان"
              ),
              shot(
                "lgtv-watch",
                "wide",
                "Playing on an LG TV: the TV's own player under the controls, and Arabic subtitles drawn by Maktaba",
                "التشغيل على تلفاز LG: مشغّل التلفاز نفسه تحت أزرار التحكم، وترجمة عربية ترسمها مكتبة"
              ),
              shot(
                "samsung-code",
                "wide",
                "The Samsung app's first screen: a code from Maktaba Cloud and its QR, with the other ways under it",
                "الشاشة الأولى في تطبيق سامسونج: رمز من Maktaba Cloud ورمز QR الخاص به، والطرق الأخرى تحته"
              ),
              shot(
                "samsung-error",
                "wide",
                "The Samsung app playing: Arabic subtitles drawn right to left, and the notice that a converted version follows",
                "تطبيق سامسونج أثناء التشغيل: ترجمة عربية مرسومة من اليمين إلى اليسار، وتنبيه بأن نسخة محوّلة ستتبع"
              ),
              shot(
                "roku-home",
                "wide",
                "Maktaba's Home on Roku: Continue watching and Recently added",
                "الرئيسية في قناة مكتبة على روكو: متابعة المشاهدة وأضيف حديثًا"
              ),
              shot(
                "roku-library",
                "wide",
                "A library on Roku: the five tabs, Play and Shuffle, the grid and its letter rail",
                "مكتبة على روكو: التبويبات الخمسة، والتشغيل والتشغيل العشوائي، والشبكة وشريط الحروف"
              ),
              shot(
                "roku-player",
                "wide",
                "Playing on Roku: Maktaba's controls, the chapter, and the audio and subtitle choices",
                "التشغيل على روكو: أزرار التحكم من مكتبة، والفصل، واختيار الصوت والترجمة"
              ),
              shot(
                "roku-subtitles",
                "wide",
                "Arabic subtitles on Roku, drawn by the channel joined and right to left",
                "ترجمة عربية على روكو، ترسمها القناة موصولة الحروف ومن اليمين إلى اليسار"
              ),
              shot(
                "roku-search",
                "wide",
                "Search on Roku: the suggestions under the keyboard with their kinds, the sort and Filters, and the results",
                "البحث على روكو: الاقتراحات تحت لوحة المفاتيح بأنواعها، والترتيب والتصفية، والنتائج"
              ),
              shot(
                "roku-search-filters",
                "wide",
                "Filters on Roku: the videos found counted by library, language, speaker, year and length, the chosen ones marked",
                "التصفية على روكو: المقاطع التي وُجدت معدودةً حسب المكتبة واللغة والمتحدث والسنة والمدة، والمختارة معلَّمة"
              ),
              shot(
                "roku-search-ai",
                "wide",
                "AI mode on Roku: the answer with its passages' numbers, and the passages that open the player at their moment",
                "وضع الذكاء الاصطناعي على روكو: الإجابة بأرقام مقاطعها، والمقاطع التي تفتح المشغّل عند لحظتها"
              ),
            ],
          },
          {
            p: t(
              "The first four screenshots are from the Apple TV app, the sign-in from the Android TV app, the next three from the Fire TV build, the next from the LG app and the next two from the Samsung app, each taken in its browser test with a pretend TV (behind the Samsung player, a frame stands in for the video), and the last four from the Roku channel, drawn by brs-engine (Roku's own renderer differs a little; behind the player, the video is black). The Android TV app, its Fire TV build and the Roku channel have the same sections as the Apple TV app, laid out for the TV's remote.",
              "أول أربع لقطات من تطبيق آبل تي في، ولقطة تسجيل الدخول من تطبيق أندرويد تي في، واللقطات الثلاث التالية من إصدار فاير تي في، والتالية من تطبيق LG واللقطتان اللتان تليانها من تطبيق سامسونج، وكلٌّ منها التُقطت في اختبار تطبيقها في المتصفح مع تلفاز وهمي (وخلف مشغّل سامسونج إطار بديل عن الفيديو)، وآخر أربع لقطات من قناة روكو كما يرسمها brs-engine (ويختلف عنه عارض روكو نفسه قليلًا، والفيديو خلف المشغّل أسود). ولتطبيق أندرويد تي في وإصداره لفاير تي في وقناة روكو أقسام تطبيق آبل تي في نفسها، مرتبةً لجهاز تحكم التلفاز."
            ),
          },
          { p: SHOTS_NOTE },
        ],
      },
    ],
  },

  {
    slug: "server",
    title: t("Maktaba, the server", "مكتبة، الخادم"),
    card: t(
      "The home itself: the server and the web app in one app for Mac, Windows and Linux.",
      "الجهاز الرئيسي نفسه: الخادم وتطبيق الويب في تطبيق واحد للماك وويندوز ولينكس."
    ),
    lead: t(
      "The app called simply Maktaba is the home itself: the server that keeps the library, transcribes the videos, runs the search and the Live TV channels, and streams to every other app. Its window shows the web app.",
      "التطبيق الذي اسمه «مكتبة» فقط هو الجهاز الرئيسي نفسه: الخادم الذي يحفظ المكتبة، ويفرّغ نصوص المقاطع، ويشغّل البحث وقنوات البث المباشر، ويبث إلى سائر التطبيقات. وتعرض نافذته تطبيق الويب."
    ),
    sections: [
      {
        h: t("Who it is for", "لمن هذا التطبيق"),
        blocks: [
          {
            p: t(
              "Whoever runs the home, on a Mac, a Windows PC or a Linux computer. Everyone else uses the other apps, or the web app in a browser.",
              "لمن يشغّل الجهاز الرئيسي على ماك أو حاسوب بنظام ويندوز أو لينكس. أما الباقون فيستعملون التطبيقات الأخرى، أو تطبيق الويب في المتصفح."
            ),
          },
        ],
      },
      {
        h: t("What it does", "ماذا يفعل"),
        blocks: [
          {
            ul: [
              t(
                "Runs the whole server on this computer: the database, the processing pipeline and the streaming. It starts when you sign in, keeps running when the window is closed, and a menu-bar or tray item shows how it is doing.",
                "يشغّل الخادم كله على هذا الحاسوب: قاعدة البيانات وخط المعالجة والبث. ويبدأ حين تسجّل الدخول إلى حاسوبك، ويستمر في العمل بعد إغلاق النافذة، ويعرض عنصر في شريط القوائم أو في منطقة الإشعارات حالته."
              ),
              t(
                "**Its own dialog for errors**: when the app reports a problem (the server could not start, an update failed, a page could not open) it says so in its own window: what happened, the programs' own error as it is, a way to the logs when this computer runs the server, and Close. The system's message box is left only for a computer that cannot show it.",
                "**نافذة خاصة للأخطاء**: حين يُبلغ التطبيق عن مشكلة (تعذّر تشغيل الخادم، أو فشل تحديث، أو تعذّر فتح صفحة) يقولها في نافذته الخاصة: ما حدث، وخطأ البرامج كما هو، وطريقًا إلى السجلات حين يشغّل هذا الحاسوب الخادم، وزر «إغلاق». ولا يبقى مربع رسائل النظام إلا لحاسوب لا يستطيع عرضها."
              ),
              t(
                "**The tray's panel**: on Windows and the Mac a click on the tray or menu-bar icon opens a small panel beside it: how the server is doing, with its colour, what it waits on (the language model's download, a release the home ordered), the update when one waits for a restart, the tray's actions, and the two ways to quit. It says what the tray menu says, in the system's language; a right click still opens the menu itself, and the arrow keys and Escape work in the panel. On Linux the desktop draws the tray menu.",
                "**لوحة منطقة الإشعارات**: على ويندوز والماك يفتح النقر على أيقونة منطقة الإشعارات أو شريط القوائم لوحة صغيرة بجانبها: حال الخادم ولونها، وما ينتظره (تنزيل النموذج اللغوي، أو إصدار طلبه الجهاز الرئيسي)، والتحديث حين ينتظر إعادة التشغيل، وإجراءات منطقة الإشعارات، وطريقتا الخروج. وتقول اللوحة ما تقوله القائمة، بلغة النظام؛ ويبقى النقر بالزر الأيمن يفتح القائمة نفسها، وتعمل الأسهم وزر Escape داخل اللوحة. أما على لينكس فيرسم سطح المكتب القائمة."
              ),
              t(
                "**Its own window frame**: on Windows and Linux the window's top bar is Maktaba's, with the system's minimize, maximize and close buttons where each system puts them (Windows 11's Snap Layouts open when the pointer rests on maximize; on GNOME the buttons follow the desktop's layout), and a menu button that lists the menu bar's items. On the Mac the traffic lights stay and the bar is drawn under them; the Mac's menu bar is in English or Arabic, as the system is. In Arabic the bar mirrors. Connected to another Maktaba, the window keeps the system's own frame.",
                "**إطار نافذة خاص به**: على ويندوز ولينكس يكون الشريط العلوي للنافذة شريط «مكتبة»، وفيه أزرار التصغير والتكبير والإغلاق حيث يضعها كل نظام (تُفتح تخطيطات الالتقاط في ويندوز 11 حين يستقر المؤشر على زر التكبير، وفي GNOME تتبع الأزرار ترتيب سطح المكتب)، وزر قائمة يعرض عناصر شريط القوائم. وعلى الماك تبقى أزرار النافذة الثلاثة ويُرسم الشريط تحتها، ويكون شريط قوائم الماك بالعربية أو الإنجليزية بحسب لغة النظام. وفي العربية ينعكس الشريط. وحين يتصل التطبيق بـ«مكتبة» أخرى تحتفظ النافذة بإطار النظام نفسه."
              ),
              t(
                "Or connects to another Maktaba: the window then shows a home that runs elsewhere, and nothing runs on this computer.",
                "أو يتصل بـ«مكتبة» أخرى: فتعرض النافذة حينئذ جهازًا رئيسيًا يعمل في مكان آخر، ولا يعمل شيء على هذا الحاسوب."
              ),
              t(
                "**First-run setup in its own window**: the admin, the libraries, the models and the optional links to other services. A pane at the start lists the five steps (welcome, what will run, your admin account, your library folders, getting Maktaba ready) under the arch from the app's icon; the welcome offers this computer or another Maktaba as two cards, with the language switch beside them, and what will run shows each part with the memory and disk it needs and the data folder. Once the setup opens a server, the main window shows it.",
                "**إعداد التشغيل الأول في نافذة خاصة به**: المدير والمكتبات والنماذج والروابط الاختيارية بخدمات أخرى. تسرد لوحة في البداية الخطوات الخمس (الترحيب، وما الذي سيعمل، وحساب المدير، ومجلدات مكتبتك، وتجهيز مكتبة) تحت القوس المأخوذ من أيقونة التطبيق؛ ويعرض الترحيب هذا الحاسوب أو «مكتبة» أخرى في بطاقتين، ومفتاح اللغة بجانبهما، وتعرض شاشة ما الذي سيعمل كل جزء مع الذاكرة والمساحة اللتين يحتاجهما ومجلد البيانات. وحين يفتح الإعداد خادمًا تعرضه النافذة الرئيسية."
              ),
              t(
                "**Server status in its own window**: **Server status** in the tray or the menu-bar item (and in the **Server** menu on Linux without a tray) opens a window with the server's state, this computer's name, the release and since when it runs, a release on its way, and a tile for each part (the library database, the server, playback and Live TV, remote access, indexing, the language model with its download, plugins) with what it waits on. Its buttons pause or resume the server, open Maktaba, the logs, **Report a problem…**, and the libraries, devices and settings pages in the main window. Closing it keeps the server running.",
                "**حالة الخادم في نافذة خاصة بها**: يفتح **حالة الخادم** في منطقة الإشعارات أو في عنصر شريط القوائم (وفي قائمة **الخادم** على لينكس بلا منطقة إشعارات) نافذةً فيها حالة الخادم، واسم هذا الحاسوب، والإصدار ومنذ متى يعمل، وإصدارًا في الطريق، وبطاقة لكل جزء (قاعدة بيانات المكتبة، والخادم، والتشغيل والبث المباشر، والوصول عن بُعد، والفهرسة، والنموذج اللغوي وتنزيله، والإضافات) مع ما ينتظره. وتوقف أزرارها الخادم مؤقتًا أو تستأنفه، وتفتح «مكتبة» والسجلات و**الإبلاغ عن مشكلة…** وصفحات المكتبات والأجهزة والإعدادات في النافذة الرئيسية. وإغلاقها يُبقي الخادم عاملًا."
              ),
              t(
                "Updates itself through signed updates; **View → Big Screen** turns the window into the big-screen view.",
                "يحدّث نفسه بتحديثات موقَّعة؛ ويحوّل الأمر **عرض ← الشاشة الكبيرة** النافذة إلى عرض الشاشة الكبيرة."
              ),
              t(
                "Keeps every part's logs for as long as the admin chooses, and groups repeated errors, which the web app's **Logs**, **Errors** and **Dashboards** pages show.",
                "يحتفظ بسجلات كل جزء المدة التي يختارها المدير، ويجمع الأخطاء المتكررة، وتعرضها صفحات **السجلات** و**الأخطاء** و**لوحات المتابعة** في تطبيق الويب."
              ),
              t(
                "**Report a problem…** in the tray and the **Help** menu opens the web app's form. If the app itself crashes, the crash is kept on this computer, scrubbed, and the web app in its window sends it to the home only when crash reports are on there (**Preferences → Privacy**).",
                "يفتح **الإبلاغ عن مشكلة…** في منطقة الإشعارات وقائمة **المساعدة** نموذجَ تطبيق الويب. وإذا توقف التطبيق نفسه فجأة، يُحفظ العطل على هذا الحاسوب منقّحًا، ولا يرسله تطبيق الويب في نافذته إلى الجهاز الرئيسي إلا حين تكون تقارير الأعطال مشغّلة هناك (**التفضيلات ← الخصوصية**)."
              ),
              t(
                "Sizes itself to the computer, or the container, it runs on. At each start it reads the memory it may use (a container's limit, not the host's RAM, with the ZFS cache on a TrueNAS box counted as free), the processor and its features, the graphics and the data disk, and picks a **tier**: **Light** under 6 GB (8 GB on ARM), **Standard** under 16 GB, **Strong** above. The tier sets defaults, such as how many pipeline workers run; anything you set yourself keeps your value. **Manage → This machine** shows what it found and why it chose the tier (for example *Standard: 6 GB, Intel graphics*), and lets an admin pick another tier. Setup needs at least 3.5 GB, so a \"4 GB\" NAS fits.",
                "يضبط نفسه على الحاسوب أو الحاوية التي يعمل فيها. ففي كل تشغيل يقرأ الذاكرة المسموح له باستعمالها (حدّ الحاوية لا ذاكرة الجهاز المضيف، مع احتساب تخزين ZFS المؤقت على أجهزة TrueNAS ذاكرةً حرّة)، والمعالج وميزاته، والرسوميات، وقرص البيانات، ثم يختار **فئة**: **خفيف** لأقل من 6 غيغابايت (8 غيغابايت على ARM)، و**قياسي** لأقل من 16 غيغابايت، و**قوي** لما فوق ذلك. وتضبط الفئة الإعدادات الافتراضية، مثل عدد عمّال المعالجة؛ أما ما تضبطه بنفسك فيبقى على قيمتك. وتعرض صفحة **الإدارة ← هذا الجهاز** ما وجده وسبب اختياره الفئة (مثل *قياسي: 6 غيغابايت، رسوميات Intel*)، ويستطيع المدير فيها اختيار فئة أخرى. ويحتاج الإعداد إلى 3.5 غيغابايت على الأقل، فيتّسع له خادم تخزين شبكي «بذاكرة 4 غيغابايت»."
              ),
              t(
                "On a small machine or a NAS, heavy work waits for **quiet hours** (01:00 to 06:00 by default on the Light and Standard tiers): a library's first scan, a transcription backlog, convert and duplicates. The queue says so, and **Run now**, on the queue's page or the library page, starts it at once. The bundled database is tuned to the tier's memory and to spinning disks; `[postgres] settings` in server.toml wins. Setup refuses a data folder on a network share or a merged share (Unraid's `/mnt/user`) and says which file system it found.",
                "على حاسوب صغير أو خادم تخزين شبكي، تنتظر المهام الثقيلة **ساعات الهدوء** (من 01:00 إلى 06:00 افتراضيًا في الفئتين الخفيفة والقياسية): الفحص الأول لمكتبة، وتراكم التفريغ، والتحويل وكشف التكرار. ويقول الطابور ذلك، ويبدأ **شغّل الآن**، في صفحة الطابور أو صفحة المكتبة، العمل فورًا. وتُضبط قاعدة البيانات المرفقة على ذاكرة الفئة وعلى الأقراص الدوّارة، ويغلب `[postgres] settings` في server.toml. ويرفض الإعداد مجلد بيانات على مشاركة شبكية أو مشاركة مدمجة (`/mnt/user` في Unraid) ويقول أي نظام ملفات وجد."
              ),
              t(
                "**Speech to text by the machine**: on Windows and Linux, x86_64 and now ARM (a Synology or other ARM NAS), the tier picks the Whisper model: **Light** keeps speech off until an admin turns it on with one tap, then uses `base` in the quiet hours only; **Standard** uses `small` (`base` on a processor without AVX2, or on ARM); **Strong** `large-v3-turbo` with AVX2 or an NVIDIA GPU, which raises any tier. **Manage → This machine** says why, lists each model's size (smaller ones are faster but make more mistakes, especially in Arabic), and shows how fast this machine transcribes: Maktaba transcribes two bundled 30-second clips, one Arabic and one English, when speech is turned on and after a model change. With the audio waiting, it estimates how long the backlog takes, and past 30 days suggests the next smaller model with both estimates. On a NAS transcription runs at low priority with one thread per two cores. The second listen stays x86_64 with an NVIDIA GPU.",
                "**تحويل الكلام إلى نص بحسب الجهاز**: على ويندوز ولينكس، بمعالجات x86_64 والآن ARM أيضًا (خادم تخزين شبكي من Synology أو غيره بمعالج ARM)، تختار الفئة نموذج Whisper: تُبقي الفئة **الخفيفة** تحويل الكلام متوقفًا حتى يفعّله مسؤول بنقرة واحدة، ثم تستعمل `base` في ساعات الهدوء فقط؛ وتستعمل **القياسية** `small` (و`base` على معالج لا يدعم AVX2 أو على ARM)؛ و**القوية** `large-v3-turbo` مع AVX2 أو معالج رسوميات من NVIDIA، وهذا المعالج يرفع النموذج في أي فئة. وتقول **الإدارة ← هذا الجهاز** السبب، وتعرض حجم كل نموذج (الأصغر أسرع لكنه يخطئ أكثر، لا سيما في العربية)، وسرعة هذا الجهاز في التفريغ: إذ يفرّغ «مكتبة» مقطعين مرفقين مدة كل منهما 30 ثانية، أحدهما عربي والآخر إنجليزي، عند تفعيل تحويل الكلام وبعد تغيير النموذج. ومع الصوت المنتظر يقدّر المدة التي يستغرقها التراكم، وإذا تجاوزت 30 يومًا اقترح النموذج الأصغر التالي مع التقديرين. وعلى خادم التخزين الشبكي يجري التفريغ بأولوية منخفضة وبخيط واحد لكل نواتين. ويبقى الاستماع الثاني على x86_64 مع معالج رسوميات من NVIDIA."
              ),
              t(
                "Converts video on a NAS's own chip: on an Intel J4125 or N100, or an AMD APU, it uses **VA-API** once a 2-second test encode works, after NVIDIA and Quick Sync (before Quick Sync on a NAS). Pass `/dev/dri` to the container and add the render device's group (`group_add`, the id from `stat -c %g /dev/dri/renderD128`); **Manage → This machine** then shows *Video: hardware (iHD), H.264 and HEVC*, or why video is in software: no render device, the group to add, or the device's own error. With no GPU the tier's limits apply (one conversion at 720p at most on Light, two at 1080p on Standard), players are told the home converts in software so they play files as they are, and a conversion past the limit waits with a message instead of stuttering.",
                "يحوّل الفيديو على شريحة خادم التخزين الشبكي نفسها: فعلى Intel J4125 أو N100 أو معالج AMD برسوميات مدمجة يستعمل **VA-API** بعد أن ينجح ترميز تجريبي مدته ثانيتان، بعد NVIDIA وQuick Sync (وقبل Quick Sync على خادم التخزين الشبكي). مرّر `/dev/dri` إلى الحاوية وأضف مجموعة جهاز العرض (`group_add`، ورقمها من `stat -c %g /dev/dri/renderD128`)؛ فتعرض صفحة **الإدارة ← هذا الجهاز** *الفيديو: عتادي (iHD)، H.264 وHEVC*، أو سبب كون الفيديو برمجيًا: لا جهاز عرض، أو المجموعة الواجب إضافتها، أو خطأ الجهاز نفسه. ومن دون معالج رسوميات تسري حدود الفئة (تحويل واحد بدقة 720p على الأكثر في الخفيفة، واثنان بدقة 1080p في القياسية)، وتُبلَّغ المشغّلات أن الجهاز الرئيسي يحوّل برمجيًا فتشغّل الملفات كما هي، وينتظر التحويل الزائد عن الحد مع رسالة بدل أن يتقطع."
              ),
              t(
                "Behind a reverse proxy (a NAS's, for example), **Manage → Storage → Trusted proxies** lists its address: forwarded client addresses are believed from it alone, so the logs and limits see each real client and nobody else on the network can claim another address.",
                "خلف وكيل عكسي (وكيل خادم التخزين الشبكي مثلًا)، تُدرَج عنوانه في **الإدارة ← التخزين ← الوكلاء الموثوقون**: فلا تُصدَّق عناوين العملاء المُمرَّرة إلا منه، فترى السجلات والحدود كل عميل حقيقي، ولا يستطيع غيره على الشبكة ادّعاء عنوان آخر."
              ),
              t(
                "On a NAS, its own updates and the NAS's catalog (TrueNAS app updates, Unraid's update check, Watchtower, a pull in Container Manager) live side by side, so neither needs turning off: a newer image goes onto the data folder at the container's next start under the same guard as an update, and an older one never replaces a newer release. **Manage → Updates** shows the release that runs against the image's, and why. An update first checks the data folder has room for the new release and its backup, and waits, saying how much it needs, when it has not; on the Light and Standard tiers speech to text and conversions pause for the backup.",
                "على جهاز NAS تعمل تحديثاته الذاتية وتحديثات متجر الجهاز (تحديثات تطبيقات TrueNAS، وفحص التحديثات في Unraid، وWatchtower، والسحب في Container Manager) جنبًا إلى جنب، فلا حاجة إلى إيقاف أيٍّ منها: توضع الصورة الأحدث في مجلد البيانات عند التشغيل التالي للحاوية بالحماية نفسها التي يمرّ بها التحديث، ولا تحلّ الصورة الأقدم أبدًا محلّ إصدار أحدث. وتعرض صفحة **الإدارة ← التحديثات** الإصدار الذي يعمل مقابل إصدار الصورة وسبب ذلك. ويتحقق التحديث أولًا من وجود مساحة في مجلد البيانات للإصدار الجديد ونسخته الاحتياطية، وينتظر ذاكرًا ما يحتاجه إن لم تتوفر؛ وفي فئتي الخفيف والقياسي يتوقف تحويل الكلام إلى نص وتحويل الفيديو أثناء النسخ الاحتياطي."
              ),
              t(
                "On a NAS another app may already use one of Maktaba's ports (8088 web, 8080 API, 8081 live TV, 54329 database). A default web, API or live TV port that is taken moves to a free one from 8780 to 8790, and setup, the log and **Manage → This machine** say where. To choose a port, set `MAKTABA_WEB_PORT`, `MAKTABA_API_PORT`, `MAKTABA_STREAM_PORT` or `MAKTABA_POSTGRES_PORT` in the container's environment: a port set there is never moved, and when another program holds it the start stops, naming the port and the variable. On a bridge network, `MAKTABA_PUBLIC_WEB_PORT` and its two siblings give the ports the NAS publishes, so the addresses Maktaba hands out name them.",
                "قد يستخدم تطبيق آخر على خادم التخزين الشبكي أحد منافذ مكتبة (8088 للويب، و8080 للواجهة البرمجية، و8081 للبث المباشر، و54329 لقاعدة البيانات). فإن كان منفذ الويب أو الواجهة البرمجية أو البث المباشر الافتراضي مشغولًا انتقل إلى منفذ حر بين 8780 و8790، ويذكر الإعداد والسجل وصفحة **الإدارة ← هذا الجهاز** إلى أين. ولتختار منفذًا اضبط `MAKTABA_WEB_PORT` أو `MAKTABA_API_PORT` أو `MAKTABA_STREAM_PORT` أو `MAKTABA_POSTGRES_PORT` في بيئة الحاوية: فالمنفذ المضبوط هناك لا يُنقل أبدًا، وإن شغله برنامج آخر توقف التشغيل ذاكرًا المنفذ والمتغير. وعلى الشبكة الجسرية يحدّد `MAKTABA_PUBLIC_WEB_PORT` وأخواه المنافذ التي ينشرها الخادم، فتذكرها العناوين التي تعطيها مكتبة."
              ),
              t(
                "An update whose database changes fail goes back the cheapest safe way, and the start says which: **kept** (what it changed so far only adds, and the release before runs on it), **undone** by the migrations' own Down scripts, or, for anything else, **restored** from the backup taken before the update. The first two take seconds where a restore of a large library takes hours. While the migrations run, Maktaba ends any database session they have waited on for more than 10 seconds, a joined machine's copy included, which then makes itself again.",
                "التحديث الذي تفشل تعديلاته على قاعدة البيانات يرجع بأرخص طريق آمن، ويذكر التشغيل أيّها: **الإبقاء** (ما غيّره حتى الآن إضافات فقط، ويعمل الإصدار السابق عليها)، أو **التراجع** بنصوص التراجع الخاصة بالترحيلات، أو في كل حالة أخرى **الاستعادة** من النسخة الاحتياطية المأخوذة قبل التحديث. يستغرق الأولان ثواني، بينما تستغرق استعادة مكتبة كبيرة ساعات. وفي أثناء الترحيلات تنهي مكتبة كل جلسة قاعدة بيانات انتظرتها أكثر من 10 ثوانٍ، ومنها نسخة جهاز منضم، فتعيد تلك النسخة بناء نفسها."
              ),
              t(
                "A NAS can be the home of several machines: computers join as nodes and take transcription and conversions, opening the NAS's folders over SMB (`/Volumes/Movies` on a Mac). On Synology, Unraid and QNAP the home works out each folder's share from where the NAS keeps it (`/volume1/Movies` is the share Movies); setup asks to confirm it, asks for the ones it cannot tell (TrueNAS, or a folder mounted elsewhere), and can mark a folder as not shared on the network. **Machines → This NAS's shares** shows and edits them. With no shared folder writable for Maktaba, nodes download speech models themselves and joining says so. A Light-tier NAS joining as a node is warned first and needs `--light-nas`.",
                "يمكن أن يكون خادم التخزين الشبكي الجهازَ الرئيسي لعدة أجهزة: تنضم الحواسيب إليه عُقدًا وتتولى التفريغ والتحويل، وتفتح مجلداته عبر SMB (`/Volumes/Movies` على ماك). وعلى Synology وUnraid وQNAP يعرف الجهاز الرئيسي مشاركة كل مجلد من مكان حفظ الخادم له (`/volume1/Movies` هو المشاركة Movies)؛ ويطلب الإعداد تأكيدها، ويسأل عمّا لا يستطيع معرفته (TrueNAS، أو مجلد مربوط في مكان آخر)، ويمكنه تعليم مجلد بأنه غير مشارك على الشبكة. وتعرضها صفحة **أجهزة الخادم ← مشاركات خادم التخزين هذا** وتعدّلها. وإن لم توجد مشاركة يستطيع Maktaba الكتابة فيها نزّلت العُقد نماذج الكلام بنفسها وقال الانضمام ذلك. ويُنبَّه خادم التخزين من الفئة الخفيفة قبل انضمامه عقدةً، ويحتاج إلى `--light-nas`."
              ),
              t(
                "Finds its updates in Maktaba's signed release feed, not in GitHub's list of every release: every 6 hours it reads one small file for its channel and platform from maktaba.tv (`/updates/v1/stable/linux-amd64.json`, for example), listing the newest 10 releases with only the files that platform installs. It checks the file's signature first: it must be Maktaba's own feed workflow, on main. A file that fails is refused and the check stops; GitHub's list is read only when the feed cannot be reached. A home with machines reads the feed of each machine's platform too. A release found bad is pulled from the feed, and every home then refuses it. The files themselves still come from GitHub Releases, each verified as before. `MAKTABA_UPDATE_FEED=off` reads GitHub's list instead.",
                "يجد تحديثاته في موجز الإصدارات الموقَّع الخاص بمكتبة، لا في قائمة GitHub بكل الإصدارات: كل 6 ساعات يقرأ ملفًا صغيرًا واحدًا لقناته ومنصته من maktaba.tv (مثل `/updates/v1/stable/linux-amd64.json`)، يسرد أحدث 10 إصدارات، ولكل إصدار الملفات التي تثبّتها تلك المنصة فقط. ويتحقق من توقيع الملف أولًا: يجب أن يكون من سير عمل الموجز الخاص بمكتبة، على الفرع main. والملف الذي يفشل يُرفض ويتوقف الفحص؛ ولا تُقرأ قائمة GitHub إلا حين يتعذّر الوصول إلى الموجز. ويقرأ المنزل الذي تنضم إليه أجهزة موجز منصة كل جهاز أيضًا. والإصدار الذي يتبيّن أنه معيب يُسحب من الموجز، فيرفضه كل منزل بعد ذلك. أما الملفات نفسها فما زالت تأتي من إصدارات GitHub، ويُتحقق من كل منها كما من قبل. ويقرأ `MAKTABA_UPDATE_FEED=off` قائمة GitHub بدلًا منه."
              ),
              t(
                "Can run with no outbound call at all: `maktaba-server serve --offline` (or `MAKTABA_OFFLINE=1`) turns off the update check, pack and model downloads, usage data and the link to Maktaba Cloud at once.",
                "ويمكن تشغيله دون أي اتصال صادر: يوقف الأمر `maktaba-server serve --offline` (أو `MAKTABA_OFFLINE=1`) التحقق من التحديثات وتنزيل الحزم والنماذج وبيانات الاستخدام والربط بسحابة مكتبة دفعةً واحدة."
              ),
            ],
          },
        ],
      },
      {
        h: t("When something breaks", "حين يتعطل شيء"),
        blocks: [
          {
            p: t(
              "The **recovery page**, at `/recovery` on the home's address, is for admins. The supervisor, the program that starts and watches every other part, serves it itself, so it works while the database or the API is down. It shows each part's state and last error, the warnings and errors of the last 15 minutes read from the log files, and the free disk space. From there an admin can restart a part, **start in safe mode** (the database, the API, updates and log search only, for one start), go back to the previous version, restore a backup or download diagnostics. On the Mac, **Open recovery page** is in the Maktaba menu.",
              "**صفحة الاستعادة**، في `/recovery` على عنوان الجهاز الرئيسي، للمدراء. يقدّمها المشرف بنفسه، وهو البرنامج الذي يشغّل كل الأجزاء الأخرى ويراقبها، فتعمل حتى حين تتوقف قاعدة البيانات أو الواجهة البرمجية. وتعرض حالة كل جزء وآخر خطأ فيه، والتحذيرات والأخطاء في آخر 15 دقيقة مقروءةً من ملفات السجل، والمساحة الحرة على القرص. ومنها يستطيع المدير إعادة تشغيل جزء، أو **البدء في الوضع الآمن** (قاعدة البيانات والواجهة البرمجية والتحديثات والبحث في السجلات فقط، لتشغيل واحد)، أو الرجوع إلى الإصدار السابق، أو استعادة نسخة احتياطية، أو تنزيل بيانات التشخيص. وعلى الماك تجد **فتح صفحة الاستعادة** في قائمة مكتبة."
            ),
          },
          {
            p: t(
              "A part that fails three times in a row is stopped until an admin restarts it. When Maktaba itself cannot start, a page offers **Try again**, safe mode and, when one is kept, the previous version; the Maktaba menu on the Mac offers the same.",
              "والجزء الذي يتعطل ثلاث مرات متتالية يُوقَف حتى يعيد المدير تشغيله. وحين لا تستطيع «مكتبة» نفسها أن تبدأ، تعرض صفحةٌ **المحاولة مجددًا** والوضع الآمن، والإصدار السابق إن كان محفوظًا؛ وتعرض قائمة مكتبة على الماك الخيارات نفسها."
            ),
          },
        ],
      },
      {
        h: t("Platforms and how to get it", "المنصات وطريقة الحصول عليه"),
        blocks: [
          {
            table: {
              head: [
                t("Platform", "المنصة"),
                t("Download from the latest release", "التنزيل من أحدث إصدار"),
              ],
              rows: [
                [
                  t(
                    "Mac with Apple silicon (macOS 15 or later)",
                    "ماك بمعالج آبل (macOS 15 أو أحدث)"
                  ),
                  t(
                    "one `.dmg`, with the whole server inside: open it and drag Maktaba into Applications; there is no Intel build",
                    "ملف `.dmg` واحد، ومعه الخادم كاملًا: افتحه واسحب مكتبة إلى مجلد التطبيقات؛ ولا توجد نسخة لمعالجات إنتل"
                  ),
                ],
                [
                  t("Windows", "ويندوز"),
                  t(
                    "`Maktaba_<ver>_x64-setup.exe`, with the server inside, installed for the current user with no administrator, in two pages (where it goes, then its progress) in English or Arabic, as Windows is",
                    "ملف `Maktaba_<ver>_x64-setup.exe` ومعه الخادم، ويُثبَّت للمستخدم الحالي دون صلاحيات المدير، في صفحتين (مكان التثبيت ثم تقدّمه) بالعربية أو الإنجليزية بحسب لغة ويندوز"
                  ),
                ],
                [
                  t("Linux (x86-64 and aarch64)", "لينكس (x86-64 وaarch64)"),
                  t(
                    "the `.AppImage`, `.deb` or `.rpm`; on a computer without a desktop, `install.sh --app` installs the server alone",
                    "ملف `.AppImage` أو `.deb` أو `.rpm`؛ وعلى حاسوب بلا واجهة رسومية يثبّت الأمر `install.sh --app` الخادم وحده"
                  ),
                ],
                [
                  t(
                    "Docker, on a NAS or a server (x86-64 and ARM64)",
                    "Docker، على جهاز NAS أو خادم (x86-64 وARM64)"
                  ),
                  t(
                    "the image `ghcr.io/hamza-labs-core/maktaba-server` with the project's compose file, which [maktaba.tv/install/docker](https://maktaba.tv/install/docker/) fills in from a few answers in the page (the user, the data and media folders, the memory tier, hardware video): QNAP's Container Station, UGREEN's and ASUSTOR's Docker apps, Portainer and Dockge take it as it is, and Unraid has a Community Applications template. It runs as whichever user the NAS gives it (never root), and its first start needs no internet. If that user cannot write the data folder, it stops at once and its log names the folder, the user and the fix",
                    "الصورة `ghcr.io/hamza-labs-core/maktaba-server` مع ملف compose الخاص بالمشروع، الذي تملؤه صفحة [maktaba.tv/install/docker](https://maktaba.tv/ar/install/docker/) من بضع إجابات داخل الصفحة نفسها (المستخدم، ومجلدا البيانات والوسائط، وفئة الذاكرة، والفيديو بالعتاد): تقبله كما هو محطة الحاويات في QNAP وتطبيقا Docker في UGREEN وASUSTOR وأداتا Portainer وDockge، ولجهاز Unraid قالب في متجر Community Applications. تعمل بأي مستخدم يعطيه لها جهاز الـNAS (ولا تعمل بصلاحيات الجذر أبدًا)، ولا يحتاج تشغيلها الأول إلى الإنترنت. وإن لم يستطع ذلك المستخدم الكتابة في مجلد البيانات توقفت فورًا وذكر سجلها المجلد والمستخدم وطريقة الإصلاح"
                  ),
                ],
                [
                  t("Synology NAS (DSM 7.2 and newer)", "جهاز Synology NAS ‏(DSM 7.2 وما بعده)"),
                  t(
                    "a Container Manager project: [maktaba.tv/install/synology](https://maktaba.tv/install/synology/) fills in its YAML from your answers (the DSM user made for Maktaba, the shared folders and which are read only, the memory, Quick Sync on a J4125 model) in the page, and walks through DSM's user, folder and permission screens. The release attaches both versions, `maktaba-synology-compose.yaml` and `maktaba-synology-compose.j4125.yaml`. On DSM the permission fixes and the container's messages name DSM's own screens, and DSM's `@eaDir`, `#recycle` and `#snapshot` folders are never library content",
                    "مشروع في Container Manager: تملأ صفحة [maktaba.tv/install/synology](https://maktaba.tv/ar/install/synology/) ملف YAML الخاص به من إجاباتك (مستخدم DSM المخصص لـ«مكتبة»، والمجلدات المشتركة وأيّها للقراءة فقط، والذاكرة، وQuick Sync على طرز J4125) داخل الصفحة نفسها، وتشرح خطوة بخطوة شاشات المستخدم والمجلد والأذونات في DSM. ويرفق الإصدار النسختين `maktaba-synology-compose.yaml` و`maktaba-synology-compose.j4125.yaml`. وعلى DSM تذكر طرق إصلاح الأذونات ورسائل الحاوية شاشات DSM نفسها، ولا تُعدّ مجلدات DSM ‏`@eaDir` و`#recycle` و`#snapshot` من محتوى المكتبة أبدًا"
                  ),
                ],
              ],
            },
          },
          {
            p: t(
              `The project's [README](https://github.com/Hamza-Labs-Core/Maktaba#install-the-home-server) has the requirements and every way to install the home.`,
              `وفي [ملف README](https://github.com/Hamza-Labs-Core/Maktaba#install-the-home-server) للمشروع المتطلبات وكل طرق تثبيت الجهاز الرئيسي.`
            ),
          },
          {
            shots: [
              shot(
                "install-synology",
                "wide",
                "maktaba.tv's Synology install page: a DS425+ with 6 GB, and the Container Manager project's YAML made from the answers",
                "صفحة تثبيت Synology على maktaba.tv: جهاز DS425+ بذاكرة 6 GB، وملف YAML لمشروع Container Manager المصنوع من الإجابات"
              ),
            ],
          },
        ],
      },
      {
        h: t("Screenshots", "لقطات الشاشة"),
        blocks: [
          {
            shots: [
              shot(
                "web-home",
                "wide",
                "The web app's Home, which the Maktaba window shows: a new series and Continue Watching",
                "الرئيسية في تطبيق الويب، وهي ما تعرضه نافذة مكتبة: سلسلة جديدة وتابع المشاهدة"
              ),
            ],
          },
          {
            p: t(
              "The window is the web app: see [the web app](/apps/web/) for its pages and the big screen.",
              "النافذة هي تطبيق الويب: انظر صفحة [تطبيق الويب](/apps/web/) لصفحاته وللشاشة الكبيرة."
            ),
          },
          { p: SHOTS_NOTE },
        ],
      },
    ],
  },

  {
    slug: "web",
    title: t("The web app and the big screen", "تطبيق الويب والشاشة الكبيرة"),
    card: t(
      "Maktaba in a browser: watching, and every page that runs the home; the big screen for a TV.",
      "مكتبة في المتصفح: للمشاهدة ولكل صفحات إدارة الجهاز الرئيسي؛ والشاشة الكبيرة للتلفاز."
    ),
    lead: t(
      "The web app is Maktaba in a browser. It is for watching, and for everything that runs the home: the libraries, the processing, the Live TV channels, the users and the settings. Its big-screen view is made for a TV or a monitor across the room.",
      "تطبيق الويب هو «مكتبة» في المتصفح. وهو للمشاهدة، ولكل ما يدير الجهاز الرئيسي: المكتبات والمعالجة وقنوات البث المباشر والمستخدمون والإعدادات. أما عرض الشاشة الكبيرة فيه فمصمَّم لتلفاز أو شاشة في الطرف الآخر من الغرفة."
    ),
    sections: [
      {
        h: t("Who it is for", "لمن هذا التطبيق"),
        blocks: [
          {
            p: t(
              "Everyone with an account on the home. Admins also see the pages that run it; the home checks each person's role on every request.",
              "لكل من له حساب على الجهاز الرئيسي. ويرى المدراء أيضًا صفحات إدارته، ويتحقق الجهاز الرئيسي من دور كل شخص في كل طلب."
            ),
          },
        ],
      },
      {
        h: t("Opening it", "فتحه"),
        blocks: [
          {
            ul: [
              t(
                "On the home's network: the home's address on port `8088`, in any modern browser; `http://` goes straight to `https://`. The browser does not know the home's own certificate, so it warns until you install it: past the warning once, download it from **Settings → This home → This home's code** and install it on the device after checking that code on a device that already trusts the home (the home's own desktop app, or an app that added it).",
                "على شبكة الجهاز الرئيسي: عنوان الجهاز الرئيسي على المنفذ `8088`، في أي متصفح حديث؛ ويذهب `http://` مباشرة إلى `https://`. لا يعرف المتصفح شهادة الجهاز الرئيسي الخاصة، فيحذّر حتى تثبّتها: بعد تجاوز التحذير مرة واحدة، نزّلها من **الإعدادات ← هذا الجهاز الرئيسي ← رمز هذا الجهاز الرئيسي** وثبّتها على الجهاز بعد التحقق من ذلك الرمز على جهاز يثق بالجهاز الرئيسي أصلًا (تطبيق سطح المكتب على الجهاز الرئيسي نفسه، أو تطبيق أضافه)."
              ),
              t(
                "From anywhere: through Maktaba Cloud, once the home is connected to it. An admin gets a claim code under **Connect a home** at [app.maktaba.tv/homes](https://app.maktaba.tv/homes) and enters it on the home in **Manage → System → Cloud status** with the subdomain the home should have; the home restarts and is connected. Each person then links their own cloud account under **Account → Linked accounts**.",
                "من أي مكان: عبر سحابة مكتبة، بعد توصيل الجهاز الرئيسي بها. يحصل المدير على رمز ربط من **توصيل منزل** في [app.maktaba.tv/homes](https://app.maktaba.tv/homes)، ويدخله في الجهاز الرئيسي من **الإدارة ← النظام ← حالة السحابة** مع النطاق الفرعي الذي يريده له؛ فيعيد الجهاز الرئيسي التشغيل ويصبح متصلًا. ثم يربط كل شخص حسابه في السحابة من **الحساب ← الحسابات المرتبطة**."
              ),
              t(
                "**Directly from the internet**, free on every plan: in **Manage → Storage**, an admin turns on **Direct access from the internet**. The home opens a port on its router (UPnP, NAT-PMP or PCP, or a port forwarded by hand), Maktaba Cloud gives it its own HTTPS certificate (the key never leaves the home) and checks it from outside, and apps then reach it at a name of its own, without the relay. The page says whether the check passed, and why not: a closed port, a firewall, another device on the port, or a provider that shares your address (CGNAT). On the home's own network, apps try its secure LAN name first; if the router blocks that name (DNS rebinding protection), they use the home's address and still check its certificate, and the page says so.",
                "**مباشرة من الإنترنت**، مجانًا في كل الخطط: في **الإدارة ← التخزين**، يفعّل المدير **الوصول المباشر من الإنترنت**. يفتح الجهاز الرئيسي منفذًا على جهاز التوجيه (UPnP أو NAT-PMP أو PCP، أو منفذًا موجَّهًا يدويًا)، وتمنحه سحابة مكتبة شهادة HTTPS خاصة به (لا يغادر المفتاح الجهاز الرئيسي) وتفحصه من الخارج، ثم تصل إليه التطبيقات باسم خاص به دون الوسيط. وتقول الصفحة هل نجح الفحص، ولماذا لم ينجح: منفذ مغلق، أو جدار حماية، أو جهاز آخر على المنفذ، أو مزوّد يشارك عنوانك مع آخرين (CGNAT). وعلى شبكة الجهاز الرئيسي نفسها، تجرّب التطبيقات اسمه الآمن على الشبكة المحلية أولًا؛ فإن حجب جهاز التوجيه ذلك الاسم (الحماية من إعادة ربط DNS)، استخدمت عنوان الجهاز وبقيت تتحقق من شهادته، وتقول الصفحة ذلك."
              ),
              t(
                "It installs as an app from the browser, and the Maktaba app on a Mac, Windows or Linux shows it in its window.",
                "ويمكن تثبيته تطبيقًا من المتصفح، ويعرضه تطبيق مكتبة في نافذته على الماك وويندوز ولينكس."
              ),
              t(
                "The user guide for every app is inside it, at `/help`, in English and Arabic.",
                "ودليل المستخدم لكل التطبيقات داخله، في `/help`، بالعربية والإنجليزية."
              ),
            ],
          },
        ],
      },
      {
        h: t("What it does", "ماذا يفعل"),
        blocks: [
          {
            ul: [
              t(
                "**Home**, **Libraries**, **Series**, **Playlists**, the **TV Guide**, whose programmes lead to their video, series and library, and **Search**, which finds what is said in the videos.",
                "**الرئيسية** و**المكتبات** و**السلاسل** و**قوائم التشغيل** و**دليل التلفاز** الذي تقود برامجه إلى مقطعها وسلسلتها ومكتبتها، و**البحث**، الذي يجد ما يُقال داخل المقاطع."
              ),
              t(
                "**Search** suggests as you type, saying what each suggestion is: an earlier search, a word the videos say, a video's title (which opens it) or a speaker. A search that finds few videos offers **Did you mean**. Chips count the videos found by library, language, speaker, year and length, and narrow the search to the ones you choose; the results sort by relevance, newest or most matches. The address keeps all of it, so a search can be shared and **Back** returns to it. A **Recent** or **Saved** search opens with the order and filters it was asked with, on any device.",
                "يقترح **البحث** أثناء الكتابة، ويبيّن نوع كل اقتراح: بحث سابق، أو كلمة تقولها المقاطع، أو عنوان مقطع (يفتحه)، أو متحدث. والبحث الذي يجد مقاطع قليلة يعرض **هل تقصد**. وتعدّ الشرائح المقاطع التي وُجدت حسب المكتبة واللغة والمتحدث والسنة والمدة، وتحصر البحث فيما تختاره منها؛ وتُرتَّب النتائج حسب الأقرب صلة أو الأحدث أو الأكثر مطابقات. ويحفظ العنوان ذلك كله، فيمكن مشاركة البحث، ويعود إليه زر **الرجوع**. ويُفتح البحث **الأخير** و**المحفوظ** بالترتيب والتصفية اللذين طُلب بهما، على أي جهاز."
              ),
              t(
                "**AI mode**, a tab beside the results, answers a question from the library: the home's language model reads the best passages and writes a short answer in the question's language. The sources show first, then the answer a sentence at a time, each sentence's numbers opening the player at the passage it comes from. A follow-up carries the conversation; when the passages do not answer, it says so and keeps them shown. Without a language model the tab says how to set one up (an admin gets the setting's link), and when an admin has turned AI mode off, or other questions are waiting, it says that.",
                "**وضع الذكاء الاصطناعي**، تبويب بجانب النتائج، يجيب عن سؤال من المكتبة: يقرأ نموذج اللغة في الجهاز الرئيسي أفضل المقاطع ويكتب إجابة قصيرة بلغة السؤال. تظهر المصادر أولًا، ثم الإجابة جملةً جملة، وأرقام كل جملة تفتح المشغّل عند المقطع الذي جاءت منه. والسؤال التالي يحمل المحادثة معه؛ وحين لا تجيب المقاطع يقول ذلك ويبقيها معروضة. ومن دون نموذج لغة يبيّن التبويب كيف يُعدّ (ويرى المسؤول رابط الإعداد)، وإذا أوقف المسؤول وضع الذكاء الاصطناعي أو كانت أسئلة أخرى تنتظر قال ذلك."
              ),
              t(
                "A video's page: resume, mark watched, favorite, add to a playlist, **Play next** and **Add to queue**, its chapters and its transcript.",
                "صفحة المقطع: المتابعة، ووضع علامة المشاهدة، والإضافة إلى المفضلة أو إلى قائمة تشغيل، و**شغّل تاليًا** و**أضف إلى قائمة الانتظار**، وفصوله، ونصه المفرَّغ."
              ),
              t(
                "A library's **Playlists** tab, **Save as smart playlist** on its filters, **Shuffle** on a series and on each season, and **Continue your queue** on Home. Admins choose how each collection shows: its name, whether it is hidden, and its rows on Recommended and Home.",
                "تبويب **قوائم التشغيل** في المكتبة، و**الحفظ كقائمة تشغيل ذكية** من مرشّحاتها، و**تشغيل عشوائي** في السلسلة وفي كل موسم، و**تابع قائمة الانتظار** في الرئيسية. ويختار المدراء طريقة عرض كل مجموعة: اسمها، وهل هي مخفية، وصفوفها في المقترحات والرئيسية."
              ),
              t(
                "**Cast to a TV**, in Chrome on the home's secure address (`https://`): the player sends the video, or the whole queue of **Play all** and **Shuffle**, to a Chromecast, a Google TV or a TV with Chromecast built in on the same Wi-Fi network, through Maktaba's own receiver. The TV fetches the video from the home itself with a cast grant (a six-hour pass for that video or queue, never the person's sign-in), so the tab can close and **Continue Watching** still follows the TV; the player shows the TV's name, play, pause and **Stop casting**, and the TV's screens follow the web app's language. There is no Cast button on `http://`, in other browsers, or through Maktaba Cloud. It appears once the build carries the Cast receiver's application ID (`shared/cast/app.json`); the contract is the [casting guide](/contributing/casting/).",
                "**البث إلى تلفاز**، في Chrome على العنوان الآمن للجهاز الرئيسي (`https://`): يرسل المشغّل المقطع، أو قائمة **تشغيل الكل** و**تشغيل عشوائي** كلها، إلى Chromecast أو Google TV أو تلفاز مدمج فيه Chromecast على شبكة Wi-Fi نفسها، عبر المستقبِل الخاص بمكتبة. يجلب التلفاز المقطع من الجهاز الرئيسي بنفسه بتصريح بث (تصريح مدته ست ساعات لذلك المقطع أو تلك القائمة، وليس تسجيل دخول الشخص أبدًا)، فيمكن إغلاق التبويب وتبقى **تابع المشاهدة** تتبع التلفاز؛ ويعرض المشغّل اسم التلفاز والتشغيل والإيقاف المؤقت و**إيقاف البث**، وتتبع شاشات التلفاز لغة تطبيق الويب. لا يظهر زر البث على `http://` ولا في المتصفحات الأخرى ولا عبر سحابة مكتبة. ويظهر حين تحمل النسخة معرّف تطبيق مستقبِل البث (`shared/cast/app.json`)؛ والعقد في [دليل البث](/contributing/casting/)."
              ),
              t(
                "**Your own menu**, behind the button with your initial: devices, **Connect an app** (the link and QR code the apps take), sessions and the apps signed in with a code, API tokens, history and preferences; and **Sign in a device**, where a code is approved.",
                "**قائمتك أنت**، خلف الزر الذي يحمل حرفك الأول: الأجهزة، و**ربط تطبيق** (الرابط ورمز QR اللذان تقبلهما التطبيقات)، والجلسات والتطبيقات المسجّل دخولها برمز، ورموز الواجهة البرمجية، والسجل، والتفضيلات؛ وصفحة **تسجيل دخول جهاز** للموافقة على الرموز."
              ),
              t(
                "**Watch** and **Manage**, a switch at the top for admins. Manage opens on an **Overview** with what needs attention first, and its menu puts the pages that run the home in seven groups (Library, Processing, Live TV, People, Plugins, System, Logs and reports), with a filter to find one by name. On a phone, **More** has one link to all of it.",
                "**المشاهدة** و**الإدارة**، مبدّل في الأعلى للمدراء. تُفتح الإدارة على **نظرة عامة** تذكر أولًا ما يحتاج إلى انتباه، وترتّب قائمتها صفحات تشغيل المنزل في سبع مجموعات (المكتبة والمعالجة والبث المباشر والأشخاص والإضافات والنظام والسجلات والبلاغات)، وفيها تصفية تجد الصفحة باسمها. وعلى الهاتف في **المزيد** رابط واحد إليها كلها."
              ),
              t(
                "**Copy details** on a full machine's card in **Machines**, for admins: each table of the home's database the machine is still copying (copying, catching up, or **Stuck** when nothing moved for 5 minutes, with how much it received and how often it was restarted), the slots the home keeps for the copy with the changes each holds against the cap, and **Repair**. Repair restarts a stuck table's copy, copying only that table again, and drops slots no table needs. The home and the machine also do this on their own: a table copy that moves nothing is restarted, a crash of the home's database no longer makes the machine copy the whole database again, and the slots can never hold more than half the database disk's free space.",
                "**تفاصيل النسخة** في بطاقة الجهاز الكامل في صفحة **أجهزة الخادم**، للمدراء: كل جدول من قاعدة بيانات الجهاز الرئيسي لا يزال الجهاز ينسخه (يُنسخ، أو يلحق بالتغييرات، أو **عالق** إذا لم يتقدّم منذ 5 دقائق، مع ما استلمه وعدد مرات إعادة تشغيله)، والفتحات التي يحتفظ بها الجهاز الرئيسي للنسخة مع التغييرات التي تحفظها كل منها مقارنةً بالحدّ، وزر **إصلاح**. يعيد الإصلاح تشغيل نسخ الجدول العالق فلا يُنسخ من جديد إلا ذلك الجدول، ويحذف الفتحات التي لا يحتاجها أي جدول. ويفعل الجهاز الرئيسي والجهاز ذلك بنفسيهما أيضًا: يُعاد تشغيل نسخ أي جدول لا يتقدّم، ولم يعد انهيار قاعدة بيانات الجهاز الرئيسي يجعل الجهاز ينسخ قاعدة البيانات كلها من جديد، ولا تحفظ الفتحات أبدًا أكثر من نصف المساحة الحرة في قرص قاعدة البيانات."
              ),
              t(
                "**Folder access** on a library's admin page: what Maktaba itself may do in the library's folders on the disk, **Read and write**, **Read only** or **No access**, and **Some files can't be read** with example files. It names the user and group Maktaba runs as, says when a folder is mounted read-only in the container, and gives each folder's fix in the NAS's own terms (Synology DSM, TrueNAS, Unraid or any other system). **Check access** checks again after a change; nothing needs adding again. A read-only library is supported: it is scanned and played as usual and keeps the subtitles Maktaba makes in the home's database, while conversion, duplicate merging, YouTube downloads, re-downloads and restores are off, each saying why. First-run setup shows the same state for each folder.",
                "**الوصول إلى المجلدات** في صفحة إدارة المكتبة: ما يستطيعه «مكتبة» نفسه في مجلدات المكتبة على القرص، **قراءة وكتابة** أو **قراءة فقط** أو **لا وصول**، و**بعض الملفات لا يمكن قراءتها** مع أمثلة منها. وتذكر المستخدم والمجموعة اللذين يعمل بهما «مكتبة»، وتقول متى يكون المجلد مربوطًا للقراءة فقط داخل الحاوية، وتعطي لكل مجلد طريقة إصلاحه بلغة جهاز التخزين الشبكي نفسه (Synology DSM أو TrueNAS أو Unraid أو أي نظام آخر). ويعيد زر **افحص الصلاحيات** الفحص بعد أي تغيير، دون حاجة إلى إضافة المكتبة من جديد. والمكتبة التي للقراءة فقط مدعومة: تُفحص وتُشغَّل كالمعتاد، وتُحفظ الترجمات التي يصنعها «مكتبة» في قاعدة بيانات الجهاز الرئيسي، بينما يتوقف التحويل ودمج المكررات وتنزيلات يوتيوب وإعادة التنزيل والاستعادة، مع ذكر السبب في كل منها. ويعرض الإعداد الأول الحالة نفسها لكل مجلد."
              ),
              t(
                "**Word review** (`/review`), for admins: the words the home doubts in its transcripts, each with its sentence, its clip, why it was flagged and the spellings suggested. Accept, correct, mark as a name, add to the dictionary or skip, for one place or every place with the same word, and undo. Beside it: **Fixes**, the **Vocabulary**, the **Language packs**, and each library's word review settings.",
                "**مراجعة الكلمات** (`/review`)، للمدراء: الكلمات التي يشكّ فيها الجهاز الرئيسي في نصوصه المفرَّغة، ومع كل منها جملتها ومقطعها الصوتي وسبب تعليمها والتهجئات المقترحة. اقبل أو صحّح أو علّم اسمًا أو أضف إلى القاموس أو تخطَّ، في موضع واحد أو في كل موضع فيه الكلمة نفسها، ويمكنك التراجع. وبجانبها: **التصحيحات** و**المفردات** و**حزم اللغات**، وإعدادات مراجعة الكلمات لكل مكتبة."
              ),
              t(
                "**Logs**, **Errors** and **Dashboards**, for admins. Logs searches every part's lines, follows one request from app to server and back, and follows new lines live. Errors groups repeated failures, with how often and since which version, and tells admins of a new one. **Diagnostics settings** choose how long logs are kept and turn on detailed logs for an hour. Dashboards draw the home's metrics over a chosen range; with several machines the Overview shows totals across them and the five most in need of attention, a machine that is offline first and named as offline, each machine by its name from the Machines page (its id beside it in the picker), says how many of how many it shows, and opens any one machine on its own.",
                "**السجلات** و**الأخطاء** و**لوحات المتابعة**، للمدراء. تبحث صفحة السجلات في أسطر كل جزء، وتتتبّع طلبًا واحدًا من التطبيق إلى الخادم وبالعكس، وتعرض الأسطر الجديدة مباشرةً. وتجمع صفحة الأخطاء الإخفاقات المتكررة، مع عدد مراتها ومنذ أي إصدار، وتنبّه المدراء إلى كل خطأ جديد. وتحدد **إعدادات التشخيص** مدة الاحتفاظ بالسجلات، وتشغّل السجلات المفصّلة لمدة ساعة. وترسم لوحات المتابعة مقاييس الجهاز الرئيسي في مدة تختارها؛ ومع عدة أجهزة تعرض النظرة العامة المجاميع عبرها والأجهزة الخمسة الأحوج إلى الانتباه، والجهاز غير المتصل أولاً مسمًّى غير متصل، وكل جهاز باسمه في صفحة أجهزة الخادم (ومعرّفه بجانبه في المنتقي)، وتذكر كم جهازًا تعرض من كم، وتفتح أي جهاز وحده."
              ),
            ],
          },
        ],
      },
      {
        h: t("The big screen", "الشاشة الكبيرة"),
        blocks: [
          {
            p: t(
              "The big screen is a full-screen view for a TV or a big monitor: **Home**, **Libraries**, **Series**, **Search**, **Live TV** and **Settings**, in large type, always in the dark library theme. It shows the same videos, watch progress and permissions as the normal view. A library opens on its tabs, as on the TV apps: **Recommended**, **Library** (Show videos or series, **Sort**, **Filter** and a letter rail, A to Z then the Arabic letters, or the other way round in Arabic), **Collections**, **Playlists** and **Categories**. **Play** and **Shuffle** in its header play the Library tab's view in its order, filters included, on the play queue; a series, a season, a collection and a playlist have their own. On a focused card, Play/Pause plays it at once, and holding OK (or the menu key) offers Play next, Add to queue, Add to playlist, Go to series and Mark watched. Back steps out: to the top of the tab, then to its tabs, then out of the library. Each tab remembers where you were. Open it with **Big screen** at the top of any page, or `g` then `b`; in the desktop apps, **View → Big Screen**, and **Start in Big Screen** opens it at launch. Leave it with **Leave big screen** in its top row; in the desktop apps, **View → Leave Big Screen**, or **View → Big Screen** again. In Arabic the screens run right to left and the arrows follow them.",
              "الشاشة الكبيرة عرض بملء الشاشة لتلفاز أو شاشة كبيرة: **الرئيسية** و**المكتبات** و**السلاسل** و**البحث** و**البث المباشر** و**الإعدادات**، بخط كبير وبمظهر المكتبة الداكن دائمًا. وتعرض المقاطع نفسها وتقدّم المشاهدة نفسه والصلاحيات نفسها التي في العرض العادي. وتُفتح المكتبة على تبويباتها كما في تطبيقات التلفاز: **المقترحات** و**المكتبة** (عرض المقاطع أو السلاسل، و**ترتيب** و**تصفية** وشريط حروف من A إلى Z ثم الحروف العربية، أو بالعكس بالعربية) و**المجموعات** و**قوائم التشغيل** و**الفئات**. ويشغّل زرّا **تشغيل** و**تشغيل عشوائي** في رأسها عرضَ تبويب المكتبة بترتيبه وتصفياته في قائمة الانتظار؛ وللسلسلة والموسم والمجموعة وقائمة التشغيل أزرارها الخاصة. وعلى البطاقة المحددة يشغّلها زر التشغيل/الإيقاف فورًا، ويعرض الضغط المطوّل على OK (أو زر القائمة) خيارات التشغيل التالي والإضافة إلى قائمة الانتظار والإضافة إلى قائمة تشغيل والانتقال إلى السلسلة وتعليمها كمُشاهَدة. ويرجع زر الرجوع خطوة خطوة: إلى أعلى التبويب، ثم إلى التبويبات، ثم إلى خارج المكتبة. ويتذكّر كل تبويب موضعك فيه. افتحها بزر **الشاشة الكبيرة** أعلى أي صفحة، أو بالضغط على `g` ثم `b`؛ وفي تطبيقات سطح المكتب بالأمر **عرض ← الشاشة الكبيرة**، ويفتحها خيار **البدء بالشاشة الكبيرة** عند التشغيل. واخرج منها بزر **الخروج من الشاشة الكبيرة** في صفها العلوي؛ وفي تطبيقات سطح المكتب بالأمر **عرض ← الخروج من الشاشة الكبيرة**، أو بالأمر **عرض ← الشاشة الكبيرة** مرة أخرى. وبالعربية تسير الشاشات من اليمين إلى اليسار، وتتبعها الأسهم."
            ),
          },
          {
            p: t(
              "**Search** on the big screen suggests from the first letter, in a list under the screen keyboard that says what each suggestion is: an earlier search, a word, a video's title (which opens it) or a speaker. **Did you mean** above the results searches the corrected words with one press, keeping the sort and filters. The results sort by **Relevance**, **Newest** or **Most matches**, and **Filters** opens a panel of the videos found counted by library, language, speaker, year and length: choose several, and **Back** closes it. The filters in use are chips above the results, each removing itself, then **Clear all filters**. The address keeps the sort and filters, so **Back** from a video returns to the same search.",
              "يقترح **البحث** في الشاشة الكبيرة من أول حرف، في قائمة تحت لوحة المفاتيح على الشاشة تبيّن نوع كل اقتراح: بحث سابق، أو كلمة، أو عنوان مقطع (يفتحه)، أو متحدث. ويبحث **هل تقصد** فوق النتائج عن الكلمات المصحَّحة بضغطة واحدة، مع إبقاء الترتيب والمرشّحات. وتُرتَّب النتائج حسب **الأقرب صلة** أو **الأحدث** أو **الأكثر مطابقات**، ويفتح زر **التصفية** لوحةً تعدّ المقاطع التي وُجدت حسب المكتبة واللغة والمتحدث والسنة والمدة: اختر منها عدة، ويغلقها **الرجوع**. وتظهر المرشّحات المستخدمة شرائحَ فوق النتائج، تُزيل كلٌّ منها نفسها، ثم **إزالة كل عوامل التصفية**. ويحفظ العنوان الترتيب والمرشّحات، فيعود **الرجوع** من المقطع إلى البحث نفسه."
            ),
          },
          {
            p: t(
              "**AI mode** sits beside **Results** above the big screen's search results, driven by the remote alone: choosing it asks the words typed as a question, and **Ask** sends the next one, typed on the screen keyboard. The sources show first, then the cited answer, newest question at the top; each citation and each source plays its video at that moment. Leaving the tab or the screen stops an answer still being written.",
              "يقع **وضع الذكاء الاصطناعي** بجانب **النتائج** فوق نتائج البحث في الشاشة الكبيرة، ويُستعمل بجهاز التحكم وحده: اختياره يسأل ما كُتب سؤالًا، و**اسأل** يرسل السؤال التالي المكتوب بلوحة المفاتيح على الشاشة. تظهر المصادر أولًا، ثم الإجابة بمصادرها، وأحدث سؤال في الأعلى؛ وكل إحالة وكل مصدر يشغّل الفيديو عند تلك اللحظة. ومغادرة التبويب أو الشاشة توقف إجابة ما زالت تُكتب."
            ),
          },
          {
            shots: [
              shot(
                "big-search",
                "wide",
                "Search on the big screen: the suggestions under the keyboard with their kinds, Did you mean, the sort and the results",
                "البحث في الشاشة الكبيرة: الاقتراحات تحت لوحة المفاتيح بأنواعها، و«هل تقصد»، والترتيب، والنتائج"
              ),
              shot(
                "big-search-filters",
                "wide",
                "The big screen's Filters panel: counts by library, language, speaker, year and length, two chosen, and the filters in use above the results",
                "لوحة التصفية في الشاشة الكبيرة: الأعداد حسب المكتبة واللغة والمتحدث والسنة والمدة، واثنان مختاران، والمرشّحات المستخدمة فوق النتائج"
              ),
              shot(
                "big-search-ai",
                "wide",
                "AI mode on the big screen: the answer with its numbered citations, then the sources, each playing its moment",
                "وضع الذكاء الاصطناعي في الشاشة الكبيرة: الإجابة بإحالاتها المرقّمة، ثم المصادر، ويشغّل كلٌّ منها لحظته"
              ),
            ],
          },
          {
            p: t(
              "**On a Samsung or LG TV.** The home also serves the big screen at `/tv/`, built for the older browser engine of a 2020 Samsung or LG TV: the Samsung and LG apps open it. It has the same screens, driven by the TV's remote: the arrows and OK, **Back**, **Play/Pause** and the media keys, and the red key for a card's actions. There is no **Leave big screen** there: **Back** on Home asks **Leave Maktaba?** first. A TV that is not signed in is sent to the home's sign-in page, then back.",
              "**على تلفاز Samsung أو LG.** يقدّم المنزل الشاشة الكبيرة أيضًا على `/tv/`، مبنيّة لمحرّك المتصفح الأقدم في تلفاز Samsung أو LG من عام 2020، ويفتحها تطبيقا Samsung وLG. فيها الشاشات نفسها، ويقودها جهاز تحكم التلفاز: الأسهم وزر الموافقة، و**الرجوع**، و**التشغيل/الإيقاف المؤقت** ومفاتيح الوسائط، والمفتاح الأحمر لإجراءات البطاقة. ولا يوجد فيها زر **الخروج من الشاشة الكبيرة**: يسأل **الرجوع** في الرئيسية أولًا **الخروج من Maktaba؟**. وإن لم يكن التلفاز مسجّل الدخول أُرسل إلى صفحة تسجيل الدخول في المنزل ثم أُعيد."
            ),
          },
          {
            shots: [
              shot(
                "tv-library",
                "wide",
                "/tv/ on a TV: a library's Library tab, its grid and the letter rail",
                "‏/tv/ على التلفاز: تبويب المكتبة في مكتبة، بشبكتها وشريط الحروف"
              ),
              shot(
                "tv-series",
                "wide",
                "/tv/ on a TV: a series with its season pills and lessons",
                "‏/tv/ على التلفاز: سلسلة بأزرار مواسمها ودروسها"
              ),
            ],
          },
          {
            table: {
              head: [
                t("To", "لـ"),
                t("Keyboard", "لوحة المفاتيح"),
                t("Game controller", "يد التحكم"),
                t("TV remote", "جهاز تحكم التلفاز"),
              ],
              rows: [
                [
                  t("Move", "التنقل"),
                  t("the arrow keys", "مفاتيح الأسهم"),
                  t("the D-pad or the left stick", "أزرار الاتجاهات أو العصا اليسرى"),
                  t("the arrows", "الأسهم"),
                ],
                [
                  t("Choose", "الاختيار"),
                  t("`Enter`", "`Enter`"),
                  t("A or ✕", "‏A أو ✕"),
                  t("OK", "‏OK"),
                ],
                [
                  t("Go back", "الرجوع"),
                  t("`Esc` or `Backspace`", "`Esc` أو `Backspace`"),
                  t("B or ○", "‏B أو ○"),
                  t("Back", "زر الرجوع"),
                ],
                [t("Search", "البحث"), t("`/`", "`/`"), t("Y or △", "‏Y أو △"), t("—", "—")],
                [
                  t("Play the focused card", "تشغيل البطاقة المحددة"),
                  t("the Play/Pause media key", "مفتاح التشغيل/الإيقاف"),
                  t("X or □", "‏X أو □"),
                  t("Play/Pause", "التشغيل/الإيقاف"),
                ],
                [
                  t("A card's actions", "خيارات البطاقة"),
                  t("hold `Enter`, or the menu key", "الضغط المطوّل على `Enter`، أو مفتاح القائمة"),
                  t("Menu or Options", "Menu أو Options"),
                  t("hold OK", "الضغط المطوّل على OK"),
                ],
              ],
            },
          },
        ],
      },
      {
        h: t("Screenshots", "لقطات الشاشة"),
        blocks: [
          {
            shots: [
              shot(
                "web-home",
                "wide",
                "The web app's Home: the menu for watching at the side, a featured video and Continue Watching",
                "الرئيسية في تطبيق الويب: قائمة المشاهدة على الجانب ومقطع مختار وتابع المشاهدة"
              ),
              shot(
                "web-manage",
                "wide",
                "Manage, for admins: the Overview, with what needs attention first and every page by group",
                "الإدارة، للمدراء: النظرة العامة، وفيها أولًا ما يحتاج إلى انتباه ثم كل الصفحات بمجموعاتها"
              ),
              shot(
                "web-library",
                "wide",
                "A library's page in the web app, with its tabs and rows",
                "صفحة مكتبة في تطبيق الويب بتبويباتها وصفوفها"
              ),
              shot(
                "web-video",
                "wide",
                "A video's page in the web app: resume, mark watched, favorite, add to a playlist",
                "صفحة مقطع في تطبيق الويب: المتابعة ووضع علامة المشاهدة والمفضلة والإضافة إلى قائمة تشغيل"
              ),
              shot(
                "web-search",
                "wide",
                "Search in the web app: a word found in a title and in what is said, in English and in Arabic, each passage with its time, the sort and the recent searches",
                "البحث في تطبيق الويب: كلمة وُجدت في عنوان وفي ما يقال، بالإنجليزية والعربية، ولكل مقطع وقته، والترتيب وعمليات البحث الأخيرة"
              ),
              shot(
                "web-search-suggest",
                "wide",
                "Suggestions as you type in the web app's Search, each with its kind: an earlier search, a word, a video's title",
                "الاقتراحات أثناء الكتابة في بحث تطبيق الويب، ولكلٍّ منها نوعه: بحث سابق، أو كلمة، أو عنوان مقطع"
              ),
              shot(
                "web-search-ai",
                "wide",
                "AI mode in the web app's Search: a question, its answer with a citation after each sentence, and the sources it was written from",
                "وضع الذكاء الاصطناعي في بحث تطبيق الويب: سؤال وإجابته وبعد كل جملة إحالتها، والمصادر التي كُتبت منها"
              ),
              shot(
                "web-review",
                "wide",
                "Word review in the web app: the flagged words, the sentence to correct, the lines around it and the spellings suggested",
                "مراجعة الكلمات في تطبيق الويب: الكلمات المعلَّمة والجملة المراد تصحيحها وما قبلها وما بعدها والتهجئات المقترحة"
              ),
              shot(
                "web-errors",
                "wide",
                "The Errors page: three error groups, with their counts, their last 14 days and their state",
                "صفحة الأخطاء: ثلاث مجموعات أخطاء مع أعدادها وآخر 14 يومًا منها وحالتها"
              ),
              shot(
                "web-logs",
                "wide",
                "The Logs page: the filters, and the lines of every part with their request ids",
                "صفحة السجلات: المرشّحات، وأسطر كل جزء مع معرّفات طلباتها"
              ),
              shot(
                "big-home",
                "wide",
                "The big screen's Home: the video to resume, then the rows",
                "الرئيسية في الشاشة الكبيرة: المقطع الذي تتابعه ثم الصفوف"
              ),
              shot(
                "big-libraries",
                "wide",
                "The big screen's Libraries, the first library in focus",
                "المكتبات في الشاشة الكبيرة، والمكتبة الأولى محددة"
              ),
            ],
          },
          {
            shots: [
              shot(
                "web-phone",
                "phone",
                "The web app on a phone: Home with the tab bar at the bottom",
                "تطبيق الويب على الهاتف: الرئيسية وشريط التبويب في الأسفل"
              ),
            ],
          },
          { p: SHOTS_NOTE },
        ],
      },
    ],
  },
];

/** Every text node of the Apps pages, with where it is (for the parity check).
 * @param {any[]} [pages] */
export function appTexts(pages = APPS) {
  const out = [];
  const add = (where, x) => out.push({ where, ...x });
  for (const pg of pages) {
    const at = `apps/${pg.slug || "index"}`;
    add(`${at} title`, pg.title);
    add(`${at} card`, pg.card);
    add(`${at} lead`, pg.lead);
    pg.sections.forEach((s, i) => {
      add(`${at} §${i + 1} heading`, s.h);
      for (const b of s.blocks) {
        if (b.p) add(`${at} §${i + 1} paragraph`, b.p);
        for (const li of b.ul ?? []) add(`${at} §${i + 1} item`, li);
        if (b.table) {
          b.table.head.forEach((c) => add(`${at} §${i + 1} table head`, c));
          b.table.rows.flat().forEach((c) => add(`${at} §${i + 1} table cell`, c));
        }
        for (const sh of b.shots ?? []) add(`${at} §${i + 1} alt of ${sh.file}`, sh.alt);
      }
    });
  }
  return out;
}

/** Every screenshot the pages show: [{page, file, kind, alt}].
 * @param {any[]} [pages] */
export function appShots(pages = APPS) {
  return pages.flatMap((pg) =>
    pg.sections.flatMap((s) =>
      s.blocks.flatMap((b) => (b.shots ?? []).map((sh) => ({ page: pg.slug, ...sh })))
    )
  );
}
