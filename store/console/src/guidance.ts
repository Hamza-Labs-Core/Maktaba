// What each check code and review reason means to a developer, in plain words, English and
// Arabic: a label, what happened, what they can do about it, and what the evidence (the check's
// detail) is. Keyed by the code or reason itself, exactly as the server sends it; a code the
// table has no entry of its own for takes its family's (manifest_bad_range: manifest). One
// module for the portal and the admin pages; a test checks every code the server can emit has
// words here in both languages.

export interface Guidance {
  /** a short name for what the check found */
  label: string;
  /** what it means */
  means: string;
  /** what the developer can do */
  todo: string;
  /** what the check's detail shows, when it has one */
  evidence?: string;
}

type Entry = { en: Guidance; ar: Guidance };

const g = (en: Guidance, ar: Guidance): Entry => ({ en, ar });

/** Check codes (report.checks[].code) and their families. */
export const CHECK_GUIDANCE: Record<string, Entry> = {
  // ---- C1: the package
  package: g(
    {
      label: "The package is not in the shape a home accepts",
      means: "The .mkplugin could not be opened the way a home opens it: a file is missing, extra, or does not match files.json.",
      todo: "Build it again with mkp pack --key, then run mkp check on the result before you submit.",
      evidence: "What the store found",
    },
    {
      label: "الحزمة ليست بالشكل الذي يقبله المنزل",
      means: "تعذّر فتح ملف ‎.mkplugin كما يفتحه المنزل: ملف ناقص أو زائد أو لا يطابق files.json.",
      todo: "أعد بناءها بالأمر mkp pack --key، ثم شغّل mkp check عليها قبل الإرسال.",
      evidence: "ما وجده المتجر",
    },
  ),
  package_missing: g(
    {
      label: "The package did not reach the store",
      means: "The checks found no package for this submission. The upload did not finish, or it expired.",
      todo: "Submit the same version again. If it happens twice, check your connection during the upload.",
    },
    {
      label: "لم تصل الحزمة إلى المتجر",
      means: "لم تجد الفحوص حزمة لهذا الإرسال. لم يكتمل الرفع، أو انتهت مدته.",
      todo: "أرسل الإصدار نفسه مجددًا. إن تكرر ذلك، تحقق من اتصالك أثناء الرفع.",
    },
  ),
  package_changed: g(
    {
      label: "The package changed after you submitted it",
      means: "The file the checks read is not the one whose digest you submitted.",
      todo: "Submit the version again with the file you mean to publish, and do not rebuild it while it uploads.",
    },
    {
      label: "تغيّرت الحزمة بعد إرسالها",
      means: "الملف الذي قرأته الفحوص ليس الملف الذي أرسلت بصمته.",
      todo: "أرسل الإصدار مجددًا بالملف الذي تريد نشره، ولا تُعِد بناءه أثناء الرفع.",
    },
  ),
  package_mismatch: g(
    {
      label: "The id or version inside is not the one submitted",
      means: "The manifest names a different plugin id or version than the submission.",
      todo: "Submit the package from this page, which reads the id and version from the file itself.",
      evidence: "The id and version in the manifest",
    },
    {
      label: "المعرّف أو الإصدار في الحزمة غير المُرسل",
      means: "يذكر البيان معرّف إضافة أو إصدارًا غير ما في الإرسال.",
      todo: "أرسل الحزمة من هذه الصفحة، فهي تقرأ المعرّف والإصدار من الملف نفسه.",
      evidence: "المعرّف والإصدار في البيان",
    },
  ),
  package_digest_mismatch: g(
    {
      label: "A file does not match its digest",
      means: "A file in the package has different bytes than files.json says.",
      todo: "Build the package again with mkp pack --key; do not edit it after packing.",
      evidence: "The file",
    },
    {
      label: "ملف لا يطابق بصمته",
      means: "محتوى ملف في الحزمة يختلف عمّا يذكره files.json.",
      todo: "أعد بناء الحزمة بالأمر mkp pack --key، ولا تعدّلها بعد ذلك.",
      evidence: "الملف",
    },
  ),
  package_too_large: g(
    {
      label: "The package is too large",
      means: "Unpacked, the package is over what a home accepts.",
      todo: "Leave test data and debug builds out of the package; build in release mode.",
      evidence: "The size",
    },
    {
      label: "الحزمة أكبر من اللازم",
      means: "حجم الحزمة بعد فكّها أكبر مما يقبله المنزل.",
      todo: "أخرج بيانات الاختبار ونسخ التصحيح من الحزمة، وابنِها بوضع الإصدار.",
      evidence: "الحجم",
    },
  ),

  // ---- C2: signature and prefix
  developer_sig_missing: g(
    {
      label: "The package is not signed",
      means: "The store accepts only packages signed with one of your registered keys.",
      todo: "Sign it with mkp pack --key, and check the key is in Signing keys.",
    },
    {
      label: "الحزمة غير موقّعة",
      means: "لا يقبل المتجر إلا حزمًا موقّعة بأحد مفاتيحك المسجّلة.",
      todo: "وقّعها بالأمر mkp pack --key، وتحقق من وجود المفتاح في مفاتيح التوقيع.",
    },
  ),
  developer_key_inactive: g(
    {
      label: "Signed with a key that is not active",
      means: "The key that signed the package is not registered to your account, or it was revoked or suspended.",
      todo: "Add the key in Signing keys, or sign with a key that is listed there as active.",
      evidence: "The key's id",
    },
    {
      label: "موقّعة بمفتاح غير فعّال",
      means: "المفتاح الذي وقّع الحزمة غير مسجّل في حسابك، أو أُبطل أو عُلّق.",
      todo: "أضف المفتاح في مفاتيح التوقيع، أو وقّع بمفتاح فعّال مدرج هناك.",
      evidence: "معرّف المفتاح",
    },
  ),
  developer_key_mismatch: g(
    {
      label: "The signature names another key",
      means: "The signature says it was made with a key other than the one that verifies it.",
      todo: "Sign again with mkp pack --key, with the key you registered.",
    },
    {
      label: "التوقيع يذكر مفتاحًا آخر",
      means: "يذكر التوقيع مفتاحًا غير الذي يتحقق منه.",
      todo: "وقّع مجددًا بالأمر mkp pack --key بالمفتاح الذي سجّلته.",
    },
  ),
  plugin_signature_invalid: g(
    {
      label: "The signature does not match",
      means: "The signature does not match this package's files, id or version, or your key.",
      todo: "Sign the final package again with mkp pack --key; anything changed after signing breaks it.",
      evidence: "What failed",
    },
    {
      label: "التوقيع لا يطابق",
      means: "التوقيع لا يطابق ملفات هذه الحزمة أو معرّفها أو إصدارها أو مفتاحك.",
      todo: "وقّع الحزمة النهائية مجددًا بالأمر mkp pack --key؛ أي تغيير بعد التوقيع يبطله.",
      evidence: "ما فشل",
    },
  ),
  developer: g(
    {
      label: "The signature does not match",
      means: "The signature does not match this package or your key.",
      todo: "Sign the final package again with mkp pack --key.",
    },
    {
      label: "التوقيع لا يطابق",
      means: "التوقيع لا يطابق هذه الحزمة أو مفتاحك.",
      todo: "وقّع الحزمة النهائية مجددًا بالأمر mkp pack --key.",
    },
  ),
  key_use_mismatch: g(
    {
      label: "Signed with the wrong kind of key",
      means: "A signature in the package was made with a key meant for something else.",
      todo: "Sign with your developer key: mkp pack --key with the id that mkp keys list shows.",
    },
    {
      label: "موقّعة بنوع خاطئ من المفاتيح",
      means: "توقيع في الحزمة صُنع بمفتاح مخصّص لغرض آخر.",
      todo: "وقّع بمفتاح المطوّر: mkp pack --key مع المعرّف الذي يظهره mkp keys list.",
    },
  ),
  prefix_unverified: g(
    {
      label: "The id is not under a prefix you verified",
      means: "Every plugin id must start with a prefix your account has proven: a domain or a community handle.",
      todo: "Verify the prefix in Plugin id prefixes, or rename the plugin under one you have.",
    },
    {
      label: "المعرّف ليس تحت بادئة وثّقتها",
      means: "يجب أن يبدأ كل معرّف إضافة ببادئة أثبتها حسابك: نطاق أو اسم في المجتمع.",
      todo: "وثّق البادئة في بادئات معرّفات الإضافات، أو أعد تسمية الإضافة تحت بادئة لديك.",
    },
  ),

  // ---- C3: the manifest
  manifest: g(
    {
      label: "The manifest has a mistake",
      means: "manifest.toml does not pass the rules a home checks it with.",
      todo: "Run mkp check on your machine: it shows the same mistake with its line.",
      evidence: "The mistake",
    },
    {
      label: "في البيان خطأ",
      means: "لا يجتاز manifest.toml القواعد التي يتحقق بها المنزل منه.",
      todo: "شغّل mkp check على جهازك: يظهر الخطأ نفسه مع سطره.",
      evidence: "الخطأ",
    },
  ),
  maktaba_upper_bound: g(
    {
      label: "The Maktaba range has no upper bound",
      means: "The store asks every plugin to say up to which Maktaba version it works, so homes are not given a plugin that may break.",
      todo: 'Give the maktaba range an upper bound, for example ">=0.3.84, <1.0.0".',
      evidence: "The range given",
    },
    {
      label: "نطاق Maktaba بلا حدّ أعلى",
      means: "يطلب المتجر من كل إضافة أن تذكر حتى أي إصدار من مكتبة تعمل، كي لا تصل المنازلَ إضافةٌ قد تتعطل.",
      todo: 'ضع حدًّا أعلى لنطاق maktaba، مثل ">=0.3.84, <1.0.0".',
      evidence: "النطاق المكتوب",
    },
  ),
  manifest_bad_range: g(
    {
      label: "The Maktaba range cannot be read",
      means: "The maktaba field is not a version range.",
      todo: 'Write it as a range, for example ">=0.3.84, <1.0.0".',
      evidence: "The field",
    },
    {
      label: "تعذّرت قراءة نطاق Maktaba",
      means: "الحقل maktaba ليس نطاق إصدارات.",
      todo: 'اكتبه نطاقًا، مثل ">=0.3.84, <1.0.0".',
      evidence: "الحقل",
    },
  ),
  manifest_reserved_id: g(
    {
      label: "The id is reserved",
      means: "The plugin id uses a name the store keeps for itself.",
      todo: "Choose another id under your own prefix.",
    },
    {
      label: "المعرّف محجوز",
      means: "يستخدم معرّف الإضافة اسمًا يحتفظ به المتجر لنفسه.",
      todo: "اختر معرّفًا آخر تحت بادئتك.",
    },
  ),
  manifest_schema_newer: g(
    {
      label: "The manifest is newer than the store knows",
      means: "The manifest's schema version is newer than the one homes read today.",
      todo: "Build with the mkp that matches the current Maktaba release.",
    },
    {
      label: "البيان أحدث مما يعرفه المتجر",
      means: "إصدار مخطط البيان أحدث مما تقرؤه المنازل اليوم.",
      todo: "ابنِ بنسخة mkp المطابقة لإصدار مكتبة الحالي.",
    },
  ),
  id_flagged: g(
    {
      label: "The id holds a word a person looks at",
      means: "The id contains a word often used to look official or to borrow another name. A reviewer looks before it is listed; nothing is wrong yet.",
      todo: "Nothing, if the name is yours to use. If it is not, choose another id for the next version.",
      evidence: "The word",
    },
    {
      label: "في المعرّف كلمة يراجعها شخص",
      means: "يحوي المعرّف كلمة تُستعمل كثيرًا لتبدو رسمية أو لاستعارة اسم آخر. يراجعها شخص قبل العرض؛ لا خطأ حتى الآن.",
      todo: "لا شيء إن كان الاسم من حقك. وإلا فاختر معرّفًا آخر للإصدار التالي.",
      evidence: "الكلمة",
    },
  ),

  // ---- C4: the component
  plugin: g(
    {
      label: "The component does not match its manifest",
      means: "The WebAssembly component imports, exports or is built in a way the manifest does not declare.",
      todo: "Run mkp check: it audits the component the same way and says what to change.",
      evidence: "What the audit found",
    },
    {
      label: "المكوّن لا يطابق بيانه",
      means: "يستورد مكوّن WebAssembly أو يصدّر أو بُني بطريقة لا يعلنها البيان.",
      todo: "شغّل mkp check: يدقق المكوّن بالطريقة نفسها ويقول ما يلزم تغييره.",
      evidence: "ما وجده التدقيق",
    },
  ),
  plugin_undeclared_import: g(
    {
      label: "The component uses a capability it does not ask for",
      means: "The component imports an interface whose capability is not in the manifest, so a home could not grant it.",
      todo: "Add the capability to [capabilities] in the manifest, or remove the call.",
      evidence: "The interface",
    },
    {
      label: "يستخدم المكوّن قدرة لا يطلبها",
      means: "يستورد المكوّن واجهة قدرتُها ليست في البيان، فلا يستطيع المنزل منحها.",
      todo: "أضف القدرة إلى [capabilities] في البيان، أو أزل الاستدعاء.",
      evidence: "الواجهة",
    },
  ),
  plugin_forbidden_import: g(
    {
      label: "The component imports something plugins may not use",
      means: "The component imports an interface no plugin is allowed, whatever it declares.",
      todo: "Remove the import; the plugin SDK's own interfaces are the ones a plugin may use.",
      evidence: "The import",
    },
    {
      label: "يستورد المكوّن ما لا يحق للإضافات",
      means: "يستورد المكوّن واجهة لا تحق لأي إضافة، مهما أعلنت.",
      todo: "أزل الاستيراد؛ واجهات حزمة تطوير الإضافات هي ما يحق للإضافة استخدامه.",
      evidence: "الاستيراد",
    },
  ),
  plugin_missing_export: g(
    {
      label: "A stage the manifest names is not in the component",
      means: "The manifest declares a stage whose export the component does not have.",
      todo: "Export the function the stage names, or remove the stage from the manifest.",
      evidence: "The export",
    },
    {
      label: "مرحلة يذكرها البيان غير موجودة في المكوّن",
      means: "يعلن البيان مرحلة لا يصدّر المكوّن دالتها.",
      todo: "صدّر الدالة التي تذكرها المرحلة، أو أزل المرحلة من البيان.",
      evidence: "الدالة المصدّرة",
    },
  ),
  plugin_api_newer: g(
    {
      label: "Built for a newer plugin API",
      means: "The component is built against a plugin API newer than the store knows.",
      todo: "Build with the plugin SDK that matches the current Maktaba release.",
    },
    {
      label: "مبنيّة لواجهة إضافات أحدث",
      means: "بُني المكوّن على واجهة إضافات أحدث مما يعرفه المتجر.",
      todo: "ابنِ بحزمة تطوير الإضافات المطابقة لإصدار مكتبة الحالي.",
    },
  ),

  // ---- C5: capabilities
  capability_audit: g(
    {
      label: "The capabilities asked for need a word",
      means: "A capability is declared that the component does not call, or one with more than low risk has no reason in the English release notes. A reviewer looks at it.",
      todo: "Drop a capability the plugin does not use. For one it does use, name it in the release notes with what it is for.",
      evidence: "Which capabilities",
    },
    {
      label: "القدرات المطلوبة تحتاج إلى توضيح",
      means: "أُعلنت قدرة لا يستدعيها المكوّن، أو قدرة فوق الخطر المنخفض بلا سبب في ملاحظات الإصدار الإنجليزية. يراجعها شخص.",
      todo: "احذف القدرة التي لا تستخدمها الإضافة. وللقدرة المستخدمة، اذكرها في ملاحظات الإصدار مع سببها.",
      evidence: "القدرات",
    },
  ),

  // ---- C6: names and texts
  strings_missing: g(
    {
      label: "Texts are missing in a language",
      means: "Every text a home shows must be there in English and in Arabic.",
      todo: "Add the missing keys to i18n/en.json or i18n/ar.json, then pack again.",
      evidence: "The missing keys",
    },
    {
      label: "نصوص ناقصة في إحدى اللغتين",
      means: "يجب أن يوجد كل نص يعرضه المنزل بالإنجليزية والعربية.",
      todo: "أضف المفاتيح الناقصة إلى i18n/en.json أو i18n/ar.json، ثم أعد الحزم.",
      evidence: "المفاتيح الناقصة",
    },
  ),
  strings_link: g(
    {
      label: "A text contains a link",
      means: "A text holds a web address, an email or a phone number. A reviewer looks at it before it is listed.",
      todo: "Links to your own docs, support or a credit are fine. Remove a link that sends people to pay or sign up elsewhere.",
      evidence: "The texts (their keys)",
    },
    {
      label: "نص يحوي رابطًا",
      means: "يحوي نص عنوان ويب أو بريدًا إلكترونيًا أو رقم هاتف. يراجعه شخص قبل العرض.",
      todo: "الروابط إلى توثيقك أو دعمك أو إشارة إلى صاحب عمل لا بأس بها. أزل الرابط الذي يرسل الناس للدفع أو التسجيل في مكان آخر.",
      evidence: "النصوص (مفاتيحها)",
    },
  ),
  name_reserved: g(
    {
      label: "The name is reserved",
      means: "The plugin's name is one the store keeps for Maktaba's own plugins or for a name in use.",
      todo: "Choose another name in i18n/en.json and i18n/ar.json.",
      evidence: "The name",
    },
    {
      label: "الاسم محجوز",
      means: "اسم الإضافة مما يحتفظ به المتجر لإضافات مكتبة أو لاسم مستخدم.",
      todo: "اختر اسمًا آخر في i18n/en.json وi18n/ar.json.",
      evidence: "الاسم",
    },
  ),

  // ---- C7: malware
  malware: g(
    {
      label: "Matched known malware",
      means: "The scan matched a rule for known malware in the component's bytes.",
      todo: "Rebuild from a clean checkout and dependencies you trust. If you think the match is wrong, answer here or write to the store.",
      evidence: "The rule",
    },
    {
      label: "مطابقة لبرمجية خبيثة معروفة",
      means: "طابق الفحص قاعدة لبرمجية خبيثة معروفة في بايتات المكوّن.",
      todo: "أعد البناء من نسخة نظيفة واعتماديات تثق بها. إن رأيت المطابقة خاطئة فراسل المتجر.",
      evidence: "القاعدة",
    },
  ),

  // ---- C8: the isolated run, on your own fixtures
  plugin_trap: g(
    {
      label: "The plugin crashed on your fixtures",
      means: "Run in isolation on the fixtures you ship, a stage stopped with an error.",
      todo: "Run mkp test on the same fixtures; the backtrace shows where.",
      evidence: "The stage, the fixture and the backtrace",
    },
    {
      label: "تعطلت الإضافة على عيّناتك",
      means: "عند تشغيلها معزولة على العيّنات التي ترفقها، توقفت مرحلة بخطأ.",
      todo: "شغّل mkp test على العيّنات نفسها؛ يُظهر تتبّع الاستدعاءات المكان.",
      evidence: "المرحلة والعيّنة وتتبّع الاستدعاءات",
    },
  ),
  plugin_timeout: g(
    {
      label: "The plugin ran past its time limit",
      means: "A stage did not finish within its time limit on your fixtures.",
      todo: "Run mkp test and make the stage faster, or ship smaller fixtures that still show it working.",
      evidence: "The stage and the fixture",
    },
    {
      label: "تجاوزت الإضافة مهلتها",
      means: "لم تنتهِ مرحلة ضمن مهلتها على عيّناتك.",
      todo: "شغّل mkp test وسرّع المرحلة، أو أرفق عيّنات أصغر تُظهر عملها.",
      evidence: "المرحلة والعيّنة",
    },
  ),
  plugin_memory: g(
    {
      label: "The plugin ran out of memory",
      means: "A stage used more memory than the plugin declares on your fixtures.",
      todo: "Declare more memory in the manifest, or use less.",
      evidence: "The stage and the fixture",
    },
    {
      label: "نفدت ذاكرة الإضافة",
      means: "استخدمت مرحلة ذاكرة أكثر مما تعلنه الإضافة على عيّناتك.",
      todo: "أعلن ذاكرة أكبر في البيان، أو قلّل الاستخدام.",
      evidence: "المرحلة والعيّنة",
    },
  ),
  memory_over_80: g(
    {
      label: "Close to its memory limit",
      means: "The plugin used over 80% of the memory it declares; on a larger file it may run out.",
      todo: "Declare more memory in the manifest, or use less.",
      evidence: "The peak",
    },
    {
      label: "قريبة من حد ذاكرتها",
      means: "استخدمت الإضافة أكثر من 80% من الذاكرة التي تعلنها؛ وقد تنفد على ملف أكبر.",
      todo: "أعلن ذاكرة أكبر في البيان، أو قلّل الاستخدام.",
      evidence: "الذروة",
    },
  ),
  plugin_harness_failed: g(
    {
      label: "The plugin could not be run",
      means: "The isolated runner could not start the plugin on your fixtures.",
      todo: "Try it with mkp test; if that works, submit again and tell the store.",
      evidence: "The runner's output",
    },
    {
      label: "تعذّر تشغيل الإضافة",
      means: "لم يستطع المشغّل المعزول تشغيل الإضافة على عيّناتك.",
      todo: "جرّبها بالأمر mkp test؛ إن عملت فأرسلها مجددًا وأخبر المتجر.",
      evidence: "مخرجات المشغّل",
    },
  ),
  runner_failed: g(
    {
      label: "The store could not run its checks",
      means: "The store's own runner failed. This is not your plugin's fault.",
      todo: "Submit the same version again.",
      evidence: "What the runner said",
    },
    {
      label: "تعذّر على المتجر تشغيل فحوصه",
      means: "تعطل مشغّل المتجر نفسه. هذا ليس خطأ إضافتك.",
      todo: "أرسل الإصدار نفسه مجددًا.",
      evidence: "ما قاله المشغّل",
    },
  ),
  runner_timeout: g(
    {
      label: "The store's checks did not finish in time",
      means: "The store's own runner took too long. This is not your plugin's fault.",
      todo: "Submit the same version again.",
    },
    {
      label: "لم تنتهِ فحوص المتجر في وقتها",
      means: "استغرق مشغّل المتجر نفسه وقتًا طويلًا. هذا ليس خطأ إضافتك.",
      todo: "أرسل الإصدار نفسه مجددًا.",
    },
  ),

  // ---- C9: changes since the last version
  diff: g(
    {
      label: "This version changes something a person looks at",
      means: "Compared with your live version, it adds exports (stages) or is over three times the size. A reviewer looks at it; nothing is wrong yet.",
      todo: "Say in the release notes what the new stages are for, or why the package grew.",
      evidence: "What changed",
    },
    {
      label: "هذا الإصدار يغيّر شيئًا يراجعه شخص",
      means: "مقارنةً بإصدارك المنشور، يضيف دوالّ مصدّرة (مراحل) أو حجمه أكبر بثلاث مرات. يراجعه شخص؛ لا خطأ حتى الآن.",
      todo: "اذكر في ملاحظات الإصدار ما المراحل الجديدة، أو لماذا كبرت الحزمة.",
      evidence: "ما تغيّر",
    },
  ),

  // ---- C10: the rebuild from source
  rebuild: g(
    {
      label: "The rebuild from source did not match",
      means: "The store builds your source archive itself and compares the result with your package.",
      todo: "Make the archive with mkp source, and build with the Rust version the store names.",
      evidence: "The build's output",
    },
    {
      label: "لم تطابق إعادة البناء من المصدر",
      means: "يبني المتجر أرشيف مصدرك بنفسه ويقارن الناتج بحزمتك.",
      todo: "أنشئ الأرشيف بالأمر mkp source، وابنِ بإصدار Rust الذي يذكره المتجر.",
      evidence: "مخرجات البناء",
    },
  ),
  source_unreadable: g(
    {
      label: "The source archive could not be opened",
      means: "The archive is not a plain .tar.zst, .tar.gz or .tar, or it is damaged.",
      todo: "Make it with mkp source and submit again.",
    },
    {
      label: "تعذّر فتح أرشيف المصدر",
      means: "الأرشيف ليس ‎.tar.zst أو ‎.tar.gz أو ‎.tar عاديًا، أو أنه تالف.",
      todo: "أنشئه بالأمر mkp source وأرسل مجددًا.",
    },
  ),
  rebuild_unsupported: g(
    {
      label: "Not rebuilt: the store rebuilds Rust only",
      means: "The store can rebuild Rust plugins only for now. A reviewer reads the source instead.",
      todo: "Nothing to do.",
    },
    {
      label: "لم يُعد البناء: يعيد المتجر بناء Rust فقط",
      means: "لا يستطيع المتجر حاليًا إلا إعادة بناء إضافات Rust. يقرأ مراجع المصدر بدل ذلك.",
      todo: "لا شيء عليك.",
    },
  ),
  rebuild_no_toolchain: g(
    {
      label: "The store's build tools were not available",
      means: "The store could not rebuild this time. This is not your plugin's fault.",
      todo: "Nothing to do; a reviewer reads the source, or submit again later.",
    },
    {
      label: "لم تتوفر أدوات البناء لدى المتجر",
      means: "تعذّرت إعادة البناء هذه المرة. هذا ليس خطأ إضافتك.",
      todo: "لا شيء عليك؛ يقرأ مراجع المصدر، أو أرسل لاحقًا.",
    },
  ),
  rebuild_offline: g(
    {
      label: "The build needs the network",
      means: "The store builds without network access, and the build tried to download dependencies.",
      todo: "Make the archive with mkp source, which vendors the dependencies.",
      evidence: "The build's output",
    },
    {
      label: "يحتاج البناء إلى الشبكة",
      means: "يبني المتجر دون شبكة، وحاول البناء تنزيل اعتماديات.",
      todo: "أنشئ الأرشيف بالأمر mkp source، الذي يضمّن الاعتماديات.",
      evidence: "مخرجات البناء",
    },
  ),
  rebuild_failed: g(
    {
      label: "The source did not build",
      means: "Building the source archive failed.",
      todo: "Build the archive itself on a clean machine (unpack it, then cargo build --release) and fix what fails.",
      evidence: "The build's output",
    },
    {
      label: "لم يُبنَ المصدر",
      means: "فشل بناء أرشيف المصدر.",
      todo: "ابنِ الأرشيف نفسه على جهاز نظيف (فكّه ثم cargo build --release) وأصلح ما يفشل.",
      evidence: "مخرجات البناء",
    },
  ),
  rebuild_differs: g(
    {
      label: "Built to different bytes than your package",
      means: "The source built, but the result is not byte for byte your package's component.",
      todo: "Build with the same Rust version as the store (named below), from the same archive, with mkp pack.",
      evidence: "The digests and the first difference",
    },
    {
      label: "بُني إلى بايتات غير بايتات حزمتك",
      means: "بُني المصدر، لكن الناتج لا يطابق مكوّن حزمتك بايتًا ببايت.",
      todo: "ابنِ بإصدار Rust نفسه الذي يستخدمه المتجر (مذكور أدناه)، من الأرشيف نفسه، بالأمر mkp pack.",
      evidence: "البصمات وأول اختلاف",
    },
  ),

  // ---- C12: the flow
  flow: g(
    {
      label: "The flow does not fit together",
      means: "The plugins of this flow, checked together, do not connect the way flow.toml says.",
      todo: "Run mkp flow with the folders of the flow's plugins; it shows the same problem.",
      evidence: "The problem",
    },
    {
      label: "التدفق لا يتّسق",
      means: "إضافات هذا التدفق، عند فحصها معًا، لا تتصل كما يقول flow.toml.",
      todo: "شغّل mkp flow على مجلدات إضافات التدفق؛ يُظهر المشكلة نفسها.",
      evidence: "المشكلة",
    },
  ),
  flow_member_refused: g(
    {
      label: "Another plugin of the flow was refused",
      means: "A flow is approved or refused as a whole, and another of its plugins was refused.",
      todo: "Open that plugin's submission, fix it, and submit the flow again.",
      evidence: "Which plugin",
    },
    {
      label: "رُفضت إضافة أخرى من التدفق",
      means: "يُقبل التدفق أو يُرفض كاملًا، وقد رُفضت إحدى إضافاته الأخرى.",
      todo: "افتح إرسال تلك الإضافة وأصلحها، ثم أرسل التدفق مجددًا.",
      evidence: "الإضافة",
    },
  ),
  flow_missing_plugin: g(
    {
      label: "A plugin of the flow is missing",
      means: "The flow names a plugin that is neither in this submission nor in the store at a version it accepts.",
      todo: "Submit that plugin with the flow, or change the version range in flow.toml.",
      evidence: "The plugin and version",
    },
    {
      label: "إضافة من التدفق مفقودة",
      means: "يذكر التدفق إضافة ليست في هذا الإرسال ولا في المتجر بإصدار يقبله.",
      todo: "أرسل تلك الإضافة مع التدفق، أو غيّر نطاق الإصدار في flow.toml.",
      evidence: "الإضافة والإصدار",
    },
  ),
  flow_cycle: g(
    {
      label: "The flow goes round in a circle",
      means: "Following the flow's events leads back to where they started.",
      todo: "Break the circle in flow.toml: one of the subscriptions must go.",
      evidence: "The circle",
    },
    {
      label: "التدفق يدور في حلقة",
      means: "تتبّع أحداث التدفق يعيد إلى نقطة البداية.",
      todo: "اكسر الحلقة في flow.toml: يجب حذف أحد الاشتراكات.",
      evidence: "الحلقة",
    },
  ),
  flow_new_event: g(
    {
      label: "The flow publishes a new event",
      means: "Compared with the flow in the store, this version adds an event. A reviewer looks at it.",
      todo: "Say in the release notes what the new event is for.",
      evidence: "The event",
    },
    {
      label: "يضيف التدفق حدثًا جديدًا",
      means: "مقارنةً بالتدفق في المتجر، يضيف هذا الإصدار حدثًا. يراجعه شخص.",
      todo: "اذكر في ملاحظات الإصدار الغرض من الحدث الجديد.",
      evidence: "الحدث",
    },
  ),
  flow_new_member: g(
    {
      label: "The flow takes in a new plugin",
      means: "Compared with the flow in the store, a plugin joins it. A reviewer looks at it.",
      todo: "Say in the release notes why the plugin joins the flow.",
      evidence: "The plugin",
    },
    {
      label: "ينضم إلى التدفق إضافة جديدة",
      means: "مقارنةً بالتدفق في المتجر، تنضم إليه إضافة. يراجعها شخص.",
      todo: "اذكر في ملاحظات الإصدار لماذا تنضم الإضافة إلى التدفق.",
      evidence: "الإضافة",
    },
  ),
  flow_new_subscription: g(
    {
      label: "The flow listens to something new",
      means: "Compared with the flow in the store, a plugin now subscribes to another's events. A reviewer looks at it.",
      todo: "Say in the release notes what it listens for and why.",
      evidence: "The subscription",
    },
    {
      label: "يستمع التدفق إلى شيء جديد",
      means: "مقارنةً بالتدفق في المتجر، صارت إضافة تشترك في أحداث أخرى. يراجعها شخص.",
      todo: "اذكر في ملاحظات الإصدار إلامَ تستمع ولماذا.",
      evidence: "الاشتراك",
    },
  ),
};

/** Review reasons (a person's rejection) and what to do about each. */
export const REASON_GUIDANCE: Record<string, Entry> = {
  misleading: g(
    {
      label: "Misleading",
      means: "The name, summary or screenshots promise something the plugin does not do, or look like someone else's.",
      todo: "Describe what the plugin does, in its own name. The reviewer's notes say which part.",
    },
    {
      label: "مضلّلة",
      means: "الاسم أو الملخص أو الصور تعد بما لا تفعله الإضافة، أو تشبه عمل غيرك.",
      todo: "صِف ما تفعله الإضافة باسمها هي. تذكر ملاحظات المراجع أي جزء.",
    },
  ),
  does_not_work: g(
    {
      label: "Does not work",
      means: "The reviewer could not get the plugin to do what it says on a real library.",
      todo: "Try it on a home with a library like the one in the notes, fix it, and submit a new version.",
    },
    {
      label: "لا تعمل",
      means: "لم يتمكن المراجع من جعل الإضافة تفعل ما تقوله على مكتبة حقيقية.",
      todo: "جرّبها على منزل بمكتبة كالتي في الملاحظات، وأصلحها، وأرسل إصدارًا جديدًا.",
    },
  ),
  asks_too_much: g(
    {
      label: "Asks for more than it needs",
      means: "The plugin asks for capabilities its features do not need.",
      todo: "Remove the capabilities the notes name, or ask for them in the version that uses them, with the reason in its release notes.",
    },
    {
      label: "تطلب أكثر مما تحتاج",
      means: "تطلب الإضافة قدرات لا تحتاجها ميزاتها.",
      todo: "أزل القدرات التي تذكرها الملاحظات، أو اطلبها في الإصدار الذي يستخدمها مع سببها في ملاحظات إصداره.",
    },
  ),
  harmful_outputs: g(
    {
      label: "Harmful outputs",
      means: "What the plugin writes to a library (tags, texts, files) could harm people or their data.",
      todo: "Change what it writes as the notes say, and test on a copy of a library.",
    },
    {
      label: "مخرجات ضارّة",
      means: "ما تكتبه الإضافة في المكتبة (وسوم، نصوص، ملفات) قد يضر الناس أو بياناتهم.",
      todo: "غيّر ما تكتبه كما تقول الملاحظات، واختبر على نسخة من مكتبة.",
    },
  ),
  malware: g(
    {
      label: "Malware",
      means: "The reviewer found code that acts against the people who install it.",
      todo: "Remove it. Write to the store if you think this is a mistake.",
    },
    {
      label: "برمجية خبيثة",
      means: "وجد المراجع شيفرة تعمل ضد من يثبّتها.",
      todo: "أزلها. راسل المتجر إن رأيت في ذلك خطأ.",
    },
  ),
  policy: g(
    {
      label: "Against the store's rules",
      means: "Something in the plugin or its listing breaks a rule of the store.",
      todo: "The reviewer's notes say which rule and where. Change it and submit a new version.",
    },
    {
      label: "مخالفة لقواعد المتجر",
      means: "شيء في الإضافة أو في عرضها يخالف قاعدة من قواعد المتجر.",
      todo: "تذكر ملاحظات المراجع القاعدة ومكانها. غيّره وأرسل إصدارًا جديدًا.",
    },
  ),
  strings: g(
    {
      label: "Texts need work",
      means: "A text is missing, unclear, machine-translated badly, or not right in one of the languages.",
      todo: "Fix the texts the notes name in i18n/en.json and i18n/ar.json.",
    },
    {
      label: "النصوص تحتاج إلى عمل",
      means: "نص ناقص أو غير واضح أو ترجمته الآلية رديئة أو غير سليم في إحدى اللغتين.",
      todo: "أصلح النصوص التي تذكرها الملاحظات في i18n/en.json وi18n/ar.json.",
    },
  ),
};

/** The table's entry for a code: its own, else its family's (the part before the first "_"). */
export function checkGuidance(code: string, lang: "en" | "ar"): Guidance | null {
  for (const k of [code, code.split("_", 1)[0]!]) if (Object.hasOwn(CHECK_GUIDANCE, k)) return CHECK_GUIDANCE[k]![lang];
  return null;
}

export function reasonGuidance(reason: string, lang: "en" | "ar"): Guidance | null {
  if (Object.hasOwn(REASON_GUIDANCE, reason)) return REASON_GUIDANCE[reason]![lang];
  // a rejection by a check carries the check's code as its reason
  return checkGuidance(reason, lang);
}
