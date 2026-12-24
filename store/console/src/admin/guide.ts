// The review guide (story 54.16 §3): every check, every code a check can give, every reason
// a version waits for a person and what the store decides on its own (a version replaced), in plain words, in English and Arabic. For each: a short label,
// what it means, what the reviewer looks at, and the usual outcome. Each code also says, for the
// developer, what they can do about it and what the check's detail shows; and each reason a
// reviewer can reject for has the same. The queue's pills, the submission's "What to check" box,
// the Review guide page and the developer portal's submission page all read this one table, and
// test/guide.test.ts fails on a code or reason the server can give that has no entry here.

export type Lang2 = { en: string; ar: string };

export interface Guidance {
  label: Lang2;
  meaning: Lang2;
  /** what the reviewer looks at, and what decides it */
  check: Lang2;
  outcome: Lang2;
}

/** For the developer (the portal's submission page): what they can do, and what the check's detail is. */
export interface ForDeveloper {
  todo: Lang2;
  evidence?: Lang2;
}

export type CodeGuide = Guidance & ForDeveloper & { id: CheckId };

export const CHECK_IDS = ["C1", "C2", "C3", "C4", "C5", "C6", "C7", "C8", "C9", "C10", "C11", "C12"] as const;
export type CheckId = (typeof CHECK_IDS)[number];

const l = (en: string, ar: string): Lang2 => ({ en, ar });

/** Each check: its name and what it looks at. */
export const CHECKS: Record<CheckId, { name: Lang2; what: Lang2 }> = {
  C1: {
    name: l("The package", "الحزمة"),
    what: l(
      "The package opens, it is the one submitted, and its files are exactly the ones its list names.",
      "تُفتح الحزمة، وهي نفسها التي أُرسلت، وملفاتها هي التي تسمّيها قائمتها لا أكثر ولا أقل.",
    ),
  },
  C2: {
    name: l("Signature and publisher", "التوقيع والناشر"),
    what: l(
      "The developer signed the package with an active key, for an id prefix they have verified.",
      "وقّع المطوّر الحزمة بمفتاح فعّال، لبادئة معرّف تحقّق منها.",
    ),
  },
  C3: {
    name: l("The manifest", "البيان"),
    what: l(
      "The manifest is valid, its id and version are the submitted ones, and the id does not borrow a name users trust.",
      "البيان صالح، ومعرّفه وإصداره هما المُرسَلان، والمعرّف لا يستعير اسمًا يثق به المستخدمون.",
    ),
  },
  C4: {
    name: l("What the code imports", "ما تستورده الشيفرة"),
    what: l(
      "The plugin's code asks the home only for what the plugin API offers and its capabilities allow.",
      "لا تطلب شيفرة الإضافة من الجهاز الرئيسي إلا ما تتيحه واجهة الإضافات وتسمح به صلاحياتها.",
    ),
  },
  C5: {
    name: l("Capabilities", "الصلاحيات"),
    what: l(
      "Each capability is used by the code, and each medium-risk one says why it is needed.",
      "كل صلاحية تستعملها الشيفرة، وكل صلاحية متوسطة الخطر تذكر سبب حاجتها.",
    ),
  },
  C6: {
    name: l("The plugin's text", "نصوص الإضافة"),
    what: l(
      "Every text is in English and Arabic, the name uses no reserved word, and no text holds a link, an email or a phone number.",
      "كل نص موجود بالإنجليزية والعربية، ولا يستعمل الاسم كلمة محجوزة، ولا يحمل أي نص رابطًا أو بريدًا أو رقم هاتف.",
    ),
  },
  C7: {
    name: l("Malware scan", "فحص البرمجيات الخبيثة"),
    what: l("Static rules on the code, and a ClamAV scan in the isolated runner.", "قواعد ثابتة على الشيفرة، وفحص ClamAV في المشغّل المعزول."),
  },
  C8: {
    name: l("A run in the sandbox", "تشغيل في بيئة معزولة"),
    what: l(
      "Each stage runs on test media in the isolated runner without crashing, running too long or using too much memory.",
      "تعمل كل مرحلة على وسائط تجريبية في المشغّل المعزول دون أن تنهار أو تطول أو تستهلك ذاكرة زائدة.",
    ),
  },
  C9: {
    name: l("Changes since the last version", "التغييرات منذ الإصدار السابق"),
    what: l(
      "What is new against the newest approved version: capabilities, panels, stages and size.",
      "الجديد مقارنةً بأحدث إصدار مقبول: الصلاحيات واللوحات والمراحل والحجم.",
    ),
  },
  C10: {
    name: l("Rebuild from source", "إعادة البناء من المصدر"),
    what: l(
      "The runner builds the submitted source and compares the result with the submitted plugin.",
      "يبني المشغّل المصدر المُرسَل ويقارن الناتج بالإضافة المُرسَلة.",
    ),
  },
  C11: {
    name: l("Content rating", "تصنيف المحتوى"),
    what: l("The rating the plugin's capabilities give it. It never stops a version.", "التصنيف الذي تمنحه صلاحيات الإضافة لها. لا يوقف أي إصدار."),
  },
  C12: {
    name: l("The flow", "التدفق"),
    what: l(
      "The plugin's place among the plugins it works with: their versions, events, cycles and the hop limit.",
      "مكان الإضافة بين الإضافات التي تعمل معها: إصداراتها وأحداثها والحلقات وحدّ القفزات.",
    ),
  },
};

// ---- the codes -------------------------------------------------------------------------

/** A refusal: the version was stopped before a person saw it; the developer was told why. */
const REFUSED: Pick<Guidance, "check" | "outcome"> = {
  check: l(
    "Nothing to approve: the version was refused automatically. If the developer asks about it, read the check's detail and confirm the refusal was right.",
    "لا شيء لقبوله: رُفض الإصدار تلقائيًا. إن سأل المطوّر عنه فاقرأ تفاصيل الفحص وتأكّد أن الرفض صحيح.",
  ),
  outcome: l(
    "Refused automatically; the developer fixes it and submits a new version.",
    "يُرفض تلقائيًا، فيصلحه المطوّر ويرسل إصدارًا جديدًا.",
  ),
};

/** The store's own trouble, not the plugin's: the checks run again. */
const STORE_SIDE: Pick<Guidance, "check" | "outcome"> = {
  check: l(
    "Nothing in the plugin to check for this. It is the store's side: the checks run again, or a store admin looks at the runner.",
    "لا شيء في الإضافة يُفحص لهذا، فالخلل من جهة المتجر: تُعاد الفحوص، أو ينظر مسؤول المتجر في المشغّل.",
  ),
  outcome: l("Checked again; the developer need not do anything.", "تُعاد الفحوص، ولا يلزم المطوّر شيء."),
};

/** The developer's side, where many codes share it. */
const PACK_AGAIN = l("Build the package again with mkp pack --key, then run mkp check on it before you submit.", "أعد بناء الحزمة بالأمر mkp pack --key، ثم شغّل mkp check عليها قبل الإرسال.");
const MANIFEST_TODO = l(
  "Run mkp check on the package folder: it shows the same mistake with its place in manifest.toml. Fix it and submit a new version.",
  "شغّل mkp check على مجلد الحزمة: يُظهر الخطأ نفسه ومكانه في manifest.toml. أصلحه وأرسل إصدارًا جديدًا.",
);
const THE_MISTAKE = l("The mistake", "الخطأ");
const SEND_AGAIN = l("Submit the same version again. This is the store's side, not your plugin's.", "أرسل الإصدار نفسه مجددًا. الخلل من جهة المتجر، لا من إضافتك.");
const FLOW_TODO = l(
  "Run mkp flow with the folders of the flow's plugins: it shows the same finding. Fix flow.toml or the manifest it names, and submit again.",
  "شغّل mkp flow على مجلدات إضافات التدفق: يُظهر الملاحظة نفسها. أصلح flow.toml أو البيان الذي تذكره، وأرسل من جديد.",
);
const THE_FINDING = l("The finding", "الملاحظة");

const refused = (label: Lang2, meaning: Lang2): Guidance => ({ label, meaning, ...REFUSED });

export const CODES: Record<string, CodeGuide> = {
  // C1: the package
  package_missing: {
    id: "C1",
    todo: l("Submit the same version again; keep the page open until both files are up.", "أرسل الإصدار نفسه مجددًا، وأبقِ الصفحة مفتوحة حتى يُرفع الملفان."),
    ...refused(l("Package not found", "الحزمة غير موجودة"), l("The uploaded package is not in the store's storage.", "الحزمة المرفوعة ليست في تخزين المتجر.")),
  },
  package_changed: {
    id: "C1",
    todo: l("Submit again with the file you mean to publish, and do not rebuild it while it uploads.", "أرسل مجددًا بالملف الذي تريد نشره، ولا تُعِد بناءه أثناء الرفع."),
    ...refused(
      l("Package changed after upload", "تغيّرت الحزمة بعد الرفع"),
      l("The package in storage is not the one whose digest was submitted.", "الحزمة في التخزين ليست التي أُرسلت بصمتها."),
    ),
  },
  package_bad_head: {
    id: "C1",
    todo: l("Choose the .mkplugin that mkp pack made, not the folder or another archive.", "اختر ملف ‎.mkplugin الذي صنعه mkp pack، لا المجلد ولا أرشيفًا آخر."),
    ...refused(l("Not a package", "ليست حزمة"), l("The file is not a compressed Maktaba package.", "الملف ليس حزمة مكتبة مضغوطة.")),
  },
  package_bad_entry: {
    id: "C1",
    todo: PACK_AGAIN,
    evidence: l("The entry", "العنصر"),
    ...refused(l("Unreadable file in the package", "ملف لا يُقرأ في الحزمة"), l("An entry of the package's archive cannot be read.", "أحد عناصر أرشيف الحزمة لا يمكن قراءته.")),
  },
  package_bad_path: {
    id: "C1",
    todo: l("Keep every file inside the package folder, with no links, and pack it again with mkp pack --key.", "أبقِ كل ملف داخل مجلد الحزمة بلا روابط، وأعد حزمها بالأمر mkp pack --key."),
    evidence: l("The path", "المسار"),
    ...refused(
      l("Unsafe file path", "مسار ملف غير آمن"),
      l("A file's path leaves the package's folder, or is a link.", "مسار أحد الملفات يخرج من مجلد الحزمة، أو هو رابط."),
    ),
  },
  package_digest_mismatch: {
    id: "C1",
    todo: l("Pack it again with mkp pack --key, and do not change any file after packing.", "أعد حزمها بالأمر mkp pack --key، ولا تغيّر أي ملف بعد الحزم."),
    evidence: l("The file", "الملف"),
    ...refused(
      l("A file does not match its list", "ملف لا يطابق قائمته"),
      l("A file's digest is not the one the package's file list gives.", "بصمة أحد الملفات ليست التي تذكرها قائمة ملفات الحزمة."),
    ),
  },
  package_missing_file: {
    id: "C1",
    todo: PACK_AGAIN,
    evidence: l("The file", "الملف"),
    ...refused(l("A listed file is missing", "ملف مذكور مفقود"), l("The package's file list names a file the package does not have.", "تذكر قائمة الملفات ملفًا ليس في الحزمة.")),
  },
  package_unlisted_file: {
    id: "C1",
    todo: l("Remove the extra file from the package folder, or pack again with mkp pack --key so the list names it.", "أزل الملف الزائد من مجلد الحزمة، أو أعد الحزم بالأمر mkp pack --key لتذكره القائمة."),
    evidence: l("The file", "الملف"),
    ...refused(l("An extra file", "ملف زائد"), l("The package has a file its file list does not name.", "في الحزمة ملف لا تذكره قائمة ملفاتها.")),
  },
  package_native_shape: {
    id: "C1",
    todo: l("Native packages are Maktaba's own: build it with Maktaba's release tools.", "الحزم الأصلية لمكتبة نفسها: ابنِها بأدوات إصدار مكتبة."),
    evidence: l("What is missing", "الناقص"),
    ...refused(
      l("Native package in the wrong shape", "حزمة أصلية بشكل خاطئ"),
      l("A native Maktaba package does not hold the files a native package needs.", "حزمة مكتبة الأصلية لا تحمل الملفات التي تحتاجها الحزمة الأصلية."),
    ),
  },
  package_too_large: {
    id: "C1",
    todo: l("Leave test data and debug builds out of the package, and build in release mode.", "أخرج بيانات الاختبار ونسخ التصحيح من الحزمة، وابنِها بوضع الإصدار."),
    evidence: l("The size", "الحجم"),
    ...refused(l("Package too large", "الحزمة أكبر من المسموح"), l("The package, unpacked, is over the size the store accepts.", "الحزمة بعد فكّها أكبر من الحجم الذي يقبله المتجر.")),
  },
  package_too_many_files: {
    id: "C1",
    todo: l("Leave out files the plugin does not need at run time, and pack again.", "أخرج الملفات التي لا تحتاجها الإضافة عند التشغيل، وأعد الحزم."),
    evidence: l("The count", "العدد"),
    ...refused(l("Too many files", "ملفات أكثر من المسموح"), l("The package has more files than the store accepts.", "في الحزمة ملفات أكثر مما يقبله المتجر.")),
  },
  plugin_trusted_field: {
    id: "C1",
    todo: l("Remove the [trusted] table from manifest.toml: it is for Maktaba's own plugins only.", "أزل جدول [trusted] من manifest.toml: هو لإضافات مكتبة نفسها فقط."),
    ...refused(
      l("Trusted settings in a third-party plugin", "إعدادات موثوقة في إضافة طرف ثالث"),
      l("Only Maktaba's own plugins may carry a [trusted] table; this one does.", "لا يحمل جدول [trusted] إلا إضافات مكتبة نفسها، وهذه تحمله."),
    ),
  },
  bad_input: {
    id: "C1",
    todo: l("Choose the .mkplugin that mkp pack made and submit again.", "اختر ملف ‎.mkplugin الذي صنعه mkp pack وأرسل مجددًا."),
    ...refused(l("Package could not be read", "تعذّرت قراءة الحزمة"), l("The package reader was given something it cannot read.", "أُعطي قارئ الحزم شيئًا لا يمكنه قراءته.")),
  },

  // C2: signature and publisher
  developer_sig_missing: {
    id: "C2",
    todo: l("Sign it with mkp pack --key, with a key listed as active in Signing keys.", "وقّعها بالأمر mkp pack --key بمفتاح فعّال مدرج في مفاتيح التوقيع."),
    ...refused(l("Not signed", "غير موقّعة"), l("The package carries no developer signature.", "لا تحمل الحزمة توقيع المطوّر.")),
  },
  developer_key_inactive: {
    id: "C2",
    todo: l("Add the key in Signing keys, or sign with a key that is listed there as active.", "أضف المفتاح في مفاتيح التوقيع، أو وقّع بمفتاح فعّال مدرج هناك."),
    evidence: l("The key's id", "معرّف المفتاح"),
    ...refused(
      l("Signing key not active", "مفتاح التوقيع غير فعّال"),
      l("The key that signed the package is not one of the developer's active keys.", "المفتاح الذي وقّع الحزمة ليس من مفاتيح المطوّر الفعّالة."),
    ),
  },
  plugin_signature_invalid: {
    id: "C2",
    todo: l("Sign the final package again with mkp pack --key; anything changed after signing breaks it.", "وقّع الحزمة النهائية مجددًا بالأمر mkp pack --key؛ أي تغيير بعد التوقيع يبطله."),
    evidence: l("What failed", "ما فشل"),
    ...refused(l("Signature does not match", "التوقيع لا يطابق"), l("The developer's signature does not match the package's files.", "توقيع المطوّر لا يطابق ملفات الحزمة.")),
  },
  developer_key_mismatch: {
    id: "C2",
    todo: l("Sign again with mkp pack --key, with the key you registered.", "وقّع مجددًا بالأمر mkp pack --key بالمفتاح الذي سجّلته."),
    ...refused(l("Signed by another key", "موقّعة بمفتاح آخر"), l("The signature names a different key from the developer's.", "يذكر التوقيع مفتاحًا غير مفتاح المطوّر.")),
  },
  key_use_mismatch: {
    id: "C2",
    todo: l("Sign with your developer key: mkp pack --key with an id that mkp keys list shows.", "وقّع بمفتاح المطوّر: mkp pack --key مع معرّف يظهره mkp keys list."),
    ...refused(l("Key used for the wrong purpose", "مفتاح استُعمل لغير غرضه"), l("The key that signed it is not a key for signing plugins.", "المفتاح الذي وقّعها ليس مفتاحًا لتوقيع الإضافات.")),
  },
  prefix_unverified: {
    id: "C2",
    todo: l("Verify the prefix in Plugin id prefixes, or rename the plugin under one you have.", "وثّق البادئة في بادئات معرّفات الإضافات، أو أعد تسمية الإضافة تحت بادئة لديك."),
    ...refused(
      l("Id prefix not verified", "بادئة المعرّف غير موثّقة"),
      l(
        "The plugin's id is not under a prefix the developer has verified (or a native package is not Maktaba's own).",
        "معرّف الإضافة ليس تحت بادئة تحقّق منها المطوّر (أو أن حزمة أصلية ليست من مكتبة نفسها).",
      ),
    ),
  },

  // C3: the manifest
  package_mismatch: {
    id: "C3",
    todo: l("Submit the package from this page, which reads the id and version from the file itself.", "أرسل الحزمة من هذه الصفحة، فهي تقرأ المعرّف والإصدار من الملف نفسه."),
    evidence: l("The id and version in the manifest", "المعرّف والإصدار في البيان"),
    ...refused(l("Not the submitted id or version", "ليس المعرّف أو الإصدار المُرسَل"), l("The manifest's id or version is not the one submitted.", "معرّف البيان أو إصداره غير المُرسَل.")),
  },
  maktaba_upper_bound: {
    id: "C3",
    todo: l("Give the maktaba range an upper bound, for example \">=0.3.84, <1.0.0\".", "ضع حدًّا أعلى لنطاق maktaba، مثل \">=0.3.84, <1.0.0\"."),
    evidence: l("The range given", "النطاق المكتوب"),
    ...refused(
      l("No upper Maktaba version", "لا حدّ أعلى لإصدار مكتبة"),
      l("The manifest's maktaba range has no upper bound, so it claims every future Maktaba.", "نطاق maktaba في البيان بلا حدّ أعلى، فيدّعي أنه يعمل مع كل إصدار قادم من مكتبة."),
    ),
  },
  id_flagged: {
    id: "C3",
    todo: l("Nothing, if the name is yours to use: a reviewer looks before it is listed. If it is not, choose another id for the next version.", "لا شيء إن كان الاسم من حقك: يراجعه شخص قبل العرض. وإلا فاختر معرّفًا آخر للإصدار التالي."),
    evidence: l("The word", "الكلمة"),
    label: l("Id may borrow a trusted name", "قد يستعير المعرّف اسمًا موثوقًا"),
    meaning: l(
      "The plugin's id holds a word the store watches for: a brand or a name users trust.",
      "في معرّف الإضافة كلمة يراقبها المتجر: علامة تجارية أو اسم يثق به المستخدمون.",
    ),
    check: l(
      "Compare the id with the developer and the plugin's name and notes. Approve if the developer owns the name, or uses the word plainly (an importer for a service that says it is unofficial). Reject (reason: Misleading) if it passes itself off as someone else's plugin.",
      "قارن المعرّف بالمطوّر واسم الإضافة وملاحظاتها. اقبل إن كان الاسم للمطوّر، أو استعمل الكلمة بوضوح (أداة استيراد لخدمة تقول إنها غير رسمية). وارفض (السبب: مضلِّلة) إن ادّعت أنها إضافة لغيره.",
    ),
    outcome: l("Approved when the name is honest; rejected as misleading otherwise.", "تُقبل إن كان الاسم صادقًا، وتُرفض لأنها مضلِّلة إن لم يكن."),
  },
  manifest_invalid: {
    id: "C3",
    todo: MANIFEST_TODO,
    evidence: THE_MISTAKE,
    ...refused(l("Manifest is not valid", "البيان غير صالح"), l("The manifest breaks one of the manifest's rules.", "يخالف البيان إحدى قواعد البيان.")),
  },
  manifest_not_toml: {
    id: "C3",
    todo: MANIFEST_TODO,
    evidence: THE_MISTAKE,
    ...refused(l("Manifest is not TOML", "البيان ليس TOML"), l("manifest.toml cannot be read as TOML.", "لا يمكن قراءة manifest.toml بصيغة TOML.")),
  },
  manifest_missing_file: {
    id: "C3",
    todo: l("Put manifest.toml, i18n/en.json and i18n/ar.json in the package folder, and pack again.", "ضع manifest.toml وi18n/en.json وi18n/ar.json في مجلد الحزمة، وأعد الحزم."),
    ...refused(l("Manifest or texts missing", "البيان أو النصوص مفقودة"), l("The package has no manifest.toml, or no English or Arabic texts.", "ليس في الحزمة manifest.toml، أو لا نصوص إنجليزية أو عربية.")),
  },
  manifest_missing_key: {
    id: "C3",
    todo: MANIFEST_TODO,
    evidence: THE_MISTAKE,
    ...refused(l("Manifest field missing", "حقل ناقص في البيان"), l("A field every manifest needs is missing.", "ينقص البيان حقل يحتاجه كل بيان.")),
  },
  manifest_unknown_key: {
    id: "C3",
    todo: MANIFEST_TODO,
    evidence: THE_MISTAKE,
    ...refused(l("Unknown manifest field", "حقل مجهول في البيان"), l("The manifest has a field the plugin API does not know.", "في البيان حقل لا تعرفه واجهة الإضافات.")),
  },
  manifest_schema_newer: {
    id: "C3",
    todo: l("Build with the mkp that matches the current Maktaba release.", "ابنِ بنسخة mkp المطابقة لإصدار مكتبة الحالي."),
    ...refused(l("Manifest format too new", "صيغة البيان أحدث من المتجر"), l("The manifest is in a newer format than the store reads.", "البيان بصيغة أحدث مما يقرؤه المتجر.")),
  },
  manifest_reserved_id: {
    id: "C3",
    todo: l("Choose an id under your own verified prefix.", "اختر معرّفًا تحت بادئتك الموثّقة."),
    ...refused(l("Reserved id", "معرّف محجوز"), l("The id is under a prefix only Maktaba may use.", "المعرّف تحت بادئة لا يستعملها إلا مكتبة.")),
  },
  manifest_bad_range: {
    id: "C3",
    todo: l("Write it as a range, for example \">=0.3.84, <1.0.0\".", "اكتبه نطاقًا، مثل \">=0.3.84, <1.0.0\"."),
    evidence: l("The field", "الحقل"),
    ...refused(l("Version range not valid", "نطاق إصدار غير صالح"), l("A version or version range in the manifest cannot be read.", "إصدار أو نطاق إصدارات في البيان لا يمكن قراءته.")),
  },
  manifest_bad_capability: {
    id: "C3",
    todo: MANIFEST_TODO,
    evidence: THE_MISTAKE,
    ...refused(l("Unknown capability", "صلاحية مجهولة"), l("The manifest asks for a capability that does not exist.", "يطلب البيان صلاحية غير موجودة.")),
  },
  manifest_duplicate_capability: {
    id: "C3",
    todo: MANIFEST_TODO,
    evidence: THE_MISTAKE,
    ...refused(l("Capability named twice", "صلاحية مذكورة مرتين"), l("The same capability is listed twice.", "الصلاحية نفسها مذكورة مرتين.")),
  },
  manifest_bad_stage: {
    id: "C3",
    todo: MANIFEST_TODO,
    evidence: THE_MISTAKE,
    ...refused(l("Stage not valid", "مرحلة غير صالحة"), l("A stage in the manifest is not valid.", "مرحلة في البيان غير صالحة.")),
  },
  manifest_duplicate_stage: {
    id: "C3",
    todo: MANIFEST_TODO,
    evidence: THE_MISTAKE,
    ...refused(l("Stage named twice", "مرحلة مذكورة مرتين"), l("Two stages share a name.", "مرحلتان باسم واحد.")),
  },
  manifest_bad_trigger: {
    id: "C3",
    todo: MANIFEST_TODO,
    evidence: THE_MISTAKE,
    ...refused(l("Trigger not valid", "مُطلِق غير صالح"), l("A stage starts on something that is not a known trigger.", "تبدأ مرحلة على شيء ليس مُطلِقًا معروفًا.")),
  },
  manifest_bad_emit: {
    id: "C3",
    todo: MANIFEST_TODO,
    evidence: THE_MISTAKE,
    ...refused(l("Emitted event not valid", "حدث صادر غير صالح"), l("A stage emits something that is not a valid event.", "تُصدر مرحلة شيئًا ليس حدثًا صالحًا.")),
  },
  manifest_bad_event: {
    id: "C3",
    todo: MANIFEST_TODO,
    evidence: THE_MISTAKE,
    ...refused(l("Event not valid", "حدث غير صالح"), l("An event the plugin declares is not valid.", "حدث تعلنه الإضافة غير صالح.")),
  },
  manifest_unknown_event: {
    id: "C3",
    todo: MANIFEST_TODO,
    evidence: THE_MISTAKE,
    ...refused(l("Unknown event", "حدث مجهول"), l("A stage uses an event that is declared nowhere.", "تستعمل مرحلة حدثًا غير معلن في أي مكان.")),
  },
  manifest_subject_mismatch: {
    id: "C3",
    todo: MANIFEST_TODO,
    evidence: THE_MISTAKE,
    ...refused(l("Event subject mismatch", "موضوع الحدث لا يطابق"), l("A stage and the event it uses are about different things.", "المرحلة والحدث الذي تستعمله عن شيئين مختلفين.")),
  },
  manifest_bad_request: {
    id: "C3",
    todo: MANIFEST_TODO,
    evidence: THE_MISTAKE,
    ...refused(l("Request not valid", "طلب غير صالح"), l("A stage may request something it cannot.", "تطلب مرحلة شيئًا لا يحق لها.")),
  },
  manifest_bad_depends: {
    id: "C3",
    todo: MANIFEST_TODO,
    evidence: THE_MISTAKE,
    ...refused(l("Dependency not valid", "اعتمادية غير صالحة"), l("A plugin the manifest depends on is not named or ranged correctly.", "إضافة يعتمد عليها البيان غير مسمّاة أو محدّدة النطاق كما يجب.")),
  },
  manifest_bad_data: {
    id: "C3",
    todo: MANIFEST_TODO,
    evidence: THE_MISTAKE,
    ...refused(l("Data table not valid", "جدول بيانات غير صالح"), l("A data table the plugin declares is not valid.", "جدول بيانات تعلنه الإضافة غير صالح.")),
  },
  manifest_bad_settings: {
    id: "C3",
    todo: MANIFEST_TODO,
    evidence: THE_MISTAKE,
    ...refused(l("Settings not valid", "إعدادات غير صالحة"), l("The plugin's settings are not valid.", "إعدادات الإضافة غير صالحة.")),
  },
  manifest_bad_screen: {
    id: "C3",
    todo: MANIFEST_TODO,
    evidence: THE_MISTAKE,
    ...refused(l("Screen or panel not valid", "شاشة أو لوحة غير صالحة"), l("A screen or panel the plugin adds is not valid.", "شاشة أو لوحة تضيفها الإضافة غير صالحة.")),
  },
  manifest_bad_action: {
    id: "C3",
    todo: MANIFEST_TODO,
    evidence: THE_MISTAKE,
    ...refused(l("Action not valid", "إجراء غير صالح"), l("An action the plugin adds is not valid.", "إجراء تضيفه الإضافة غير صالح.")),
  },
  manifest_bad_schedule: {
    id: "C3",
    todo: MANIFEST_TODO,
    evidence: THE_MISTAKE,
    ...refused(l("Schedule not valid", "جدول تشغيل غير صالح"), l("A schedule in the manifest cannot be read.", "جدول تشغيل في البيان لا يمكن قراءته.")),
  },
  manifest_bad_platform: {
    id: "C3",
    todo: MANIFEST_TODO,
    evidence: THE_MISTAKE,
    ...refused(l("Platform not valid", "منصّة غير صالحة"), l("The manifest names a platform the store does not know.", "يذكر البيان منصّة لا يعرفها المتجر.")),
  },
  manifest_missing_string: {
    id: "C3",
    todo: l("Add the text to i18n/en.json and i18n/ar.json, or use a key they have.", "أضف النص إلى i18n/en.json وi18n/ar.json، أو استعمل مفتاحًا موجودًا فيهما."),
    evidence: l("The key", "المفتاح"),
    ...refused(l("Text missing", "نص ناقص"), l("The manifest names a text the plugin's texts do not have.", "يذكر البيان نصًا ليس في نصوص الإضافة.")),
  },
  manifest_string_too_long: {
    id: "C3",
    todo: l("Shorten the text in both languages.", "اختصر النص في اللغتين."),
    evidence: l("The key", "المفتاح"),
    ...refused(l("Text too long", "نص أطول من المسموح"), l("One of the plugin's texts is over the length allowed.", "أحد نصوص الإضافة أطول من المسموح.")),
  },

  // C4: what the code imports
  plugin_not_component: {
    id: "C4",
    todo: l("Build with mkp build, which makes a WebAssembly component, and pack again.", "ابنِ بالأمر mkp build الذي يصنع مكوّن WebAssembly، وأعد الحزم."),
    ...refused(l("Not a plugin component", "ليست مكوّن إضافة"), l("plugin.wasm is not a WebAssembly component.", "الملف plugin.wasm ليس مكوّن WebAssembly.")),
  },
  plugin_api_newer: {
    id: "C4",
    todo: l("Build with the plugin SDK that matches the current Maktaba release.", "ابنِ بحزمة تطوير الإضافات المطابقة لإصدار مكتبة الحالي."),
    ...refused(l("Plugin API too new", "واجهة الإضافات أحدث"), l("The plugin was built for a newer plugin API than the store's.", "بُنيت الإضافة لواجهة إضافات أحدث من التي لدى المتجر.")),
  },
  plugin_forbidden_import: {
    id: "C4",
    todo: l("Remove the import; a plugin may use only the plugin SDK's interfaces.", "أزل الاستيراد؛ لا يحق للإضافة إلا واجهات حزمة تطوير الإضافات."),
    evidence: l("The import", "الاستيراد"),
    ...refused(l("Imports something forbidden", "تستورد شيئًا ممنوعًا"), l("The code imports an interface no plugin may use.", "تستورد الشيفرة واجهة لا يحق لأي إضافة استعمالها.")),
  },
  plugin_undeclared_import: {
    id: "C4",
    todo: l("Add the capability to [capabilities] in the manifest, or remove the call.", "أضف الصلاحية إلى [capabilities] في البيان، أو أزل الاستدعاء."),
    evidence: l("The interface", "الواجهة"),
    ...refused(
      l("Uses a capability it did not declare", "تستعمل صلاحية لم تعلنها"),
      l("The code imports an interface whose capability the manifest does not declare.", "تستورد الشيفرة واجهة لم يعلن البيان صلاحيتها."),
    ),
  },
  plugin_missing_export: {
    id: "C4",
    todo: l("Export the function the stage names, or remove the stage from the manifest.", "صدّر الدالة التي تذكرها المرحلة، أو أزل المرحلة من البيان."),
    evidence: l("The export", "الدالة المصدّرة"),
    ...refused(l("A stage is missing from the code", "مرحلة غير موجودة في الشيفرة"), l("The manifest names a stage the code does not export.", "يذكر البيان مرحلة لا تصدّرها الشيفرة.")),
  },

  // C5: capabilities
  capability_audit: {
    id: "C5",
    todo: l("Drop a capability the plugin does not use. For one it does use, name it in the English release notes with what it is for.", "احذف الصلاحية التي لا تستخدمها الإضافة. وللصلاحية المستخدمة، اذكرها في ملاحظات الإصدار الإنجليزية مع سببها."),
    evidence: l("Which capabilities", "الصلاحيات"),
    label: l("Capability unused or unexplained", "صلاحية غير مستعملة أو بلا سبب"),
    meaning: l(
      "The plugin declares a capability its code never uses, or a medium-risk one without saying why it needs it.",
      "تعلن الإضافة صلاحية لا تستعملها شيفرتها، أو صلاحية متوسطة الخطر دون أن تذكر سبب حاجتها.",
    ),
    check: l(
      "Read each capability named below, what it allows and the reason the developer gives. Approve if each one fits what the plugin says it does. Reject (reason: Asks for more than it needs) if it asks for access it has no use for, or ask the developer to drop it or say why.",
      "اقرأ كل صلاحية مذكورة أدناه وما تسمح به والسبب الذي يذكره المطوّر. اقبل إن ناسبت كل واحدة ما تقول الإضافة إنها تفعله. وارفض (السبب: تطلب أكثر مما تحتاج) إن طلبت وصولًا لا حاجة لها به، أو اسأل المطوّر أن يحذفها أو يذكر سببها.",
    ),
    outcome: l("Often approved; otherwise asked to drop the capability or explain it.", "تُقبل غالبًا، وإلا يُسأل المطوّر أن يحذف الصلاحية أو يشرحها."),
  },

  // C6: the plugin's text
  strings_missing: {
    id: "C6",
    todo: l("Add the missing keys to i18n/en.json or i18n/ar.json, then pack again.", "أضف المفاتيح الناقصة إلى i18n/en.json أو i18n/ar.json، ثم أعد الحزم."),
    evidence: l("The missing keys", "المفاتيح الناقصة"),
    ...refused(l("Text missing in one language", "نص ناقص في إحدى اللغتين"), l("A text exists in English or Arabic but not in both.", "نص موجود بالإنجليزية أو العربية لا بكلتيهما.")),
  },
  name_reserved: {
    id: "C6",
    todo: l("Choose another name in i18n/en.json and i18n/ar.json.", "اختر اسمًا آخر في i18n/en.json وi18n/ar.json."),
    evidence: l("The name", "الاسم"),
    ...refused(
      l("Name uses a reserved word", "الاسم يستعمل كلمة محجوزة"),
      l("The plugin's name has a word kept for Maktaba itself (Maktaba, official).", "في اسم الإضافة كلمة محفوظة لمكتبة نفسها (مكتبة، رسمي)."),
    ),
  },
  strings_link: {
    id: "C6",
    todo: l("A reviewer will look at it. Links to your own docs, support or a credit are fine; remove one that sends people to pay or sign up elsewhere.", "سيراجعه شخص. الروابط إلى توثيقك أو دعمك أو إشارة إلى صاحب عمل لا بأس بها؛ أزل الرابط الذي يرسل الناس للدفع أو التسجيل في مكان آخر."),
    evidence: l("The texts (their keys)", "النصوص (مفاتيحها)"),
    label: l("Text contains a link", "نص فيه رابط"),
    meaning: l(
      "One of the plugin's texts holds a web address, an email or a phone number, and users will see it in the app.",
      "أحد نصوص الإضافة فيه عنوان موقع أو بريد أو رقم هاتف، وسيراه المستخدمون في التطبيق.",
    ),
    check: l(
      "Read each text below, in both languages; the link is marked. Approve if it is a credit, the developer's own site or the plugin's documentation. Reject (reason: Misleading, or Policy) if it sends users to ads, payment or an unrelated site. Expected for Maktaba's own plugins when the text is a credit: for a release Maktaba's own job submits, it adds no review reason.",
      "اقرأ كل نص أدناه باللغتين، والرابط معلَّم. اقبل إن كان إشارة إلى مصدر، أو موقع المطوّر نفسه، أو توثيق الإضافة. وارفض (السبب: مضلِّلة، أو السياسة) إن أرسل المستخدمين إلى إعلانات أو دفع أو موقع لا صلة له. ومتوقَّع في إضافات مكتبة نفسها حين يكون النص إشارة إلى مصدر: ولا يضيف سببًا للمراجعة في إصدار ترسله مهمة مكتبة نفسها.",
    ),
    outcome: l("Usually approved: most links are credits or documentation.", "يُقبل غالبًا: أكثر الروابط إشارات إلى مصادر أو توثيق."),
  },

  // C7: malware
  malware: {
    id: "C7",
    todo: l("Rebuild from a clean checkout and dependencies you trust. If you think the match is wrong, write to the store.", "أعد البناء من نسخة نظيفة واعتماديات تثق بها. إن رأيت المطابقة خاطئة فراسل المتجر."),
    evidence: l("The rule", "القاعدة"),
    ...refused(
      l("Malware found", "وُجدت برمجية خبيثة"),
      l("The static rules or the ClamAV scan matched known malware.", "طابقت القواعد الثابتة أو فحص ClamAV برمجية خبيثة معروفة."),
    ),
  },

  // C8: the sandbox run
  plugin_trap: {
    id: "C8",
    todo: l("Run mkp test on the same fixtures; the backtrace shows where it stopped.", "شغّل mkp test على العيّنات نفسها؛ يُظهر تتبّع الاستدعاءات مكان التوقف."),
    evidence: l("The stage, the fixture and the backtrace", "المرحلة والعيّنة وتتبّع الاستدعاءات"),
    ...refused(l("Crashed in the sandbox", "انهارت في البيئة المعزولة"), l("A stage crashed while running on test media.", "انهارت مرحلة أثناء عملها على وسائط تجريبية.")),
  },
  plugin_timeout: {
    id: "C8",
    todo: l("Run mkp test and make the stage faster, or ship smaller fixtures that still show it working.", "شغّل mkp test وسرّع المرحلة، أو أرفق عيّنات أصغر تُظهر عملها."),
    evidence: l("The stage and the fixture", "المرحلة والعيّنة"),
    ...refused(l("Ran too long in the sandbox", "طال تشغيلها في البيئة المعزولة"), l("A stage did not finish in the time allowed.", "لم تنتهِ مرحلة في الوقت المسموح.")),
  },
  plugin_memory: {
    id: "C8",
    todo: l("Declare more memory in the manifest, or use less.", "أعلن ذاكرة أكبر في البيان، أو قلّل الاستخدام."),
    evidence: l("The stage and the fixture", "المرحلة والعيّنة"),
    ...refused(l("Ran out of memory", "نفدت الذاكرة"), l("A stage used more memory than the plugin declares.", "استعملت مرحلة ذاكرة أكثر مما تعلنه الإضافة.")),
  },
  memory_over_80: {
    id: "C8",
    todo: l("Declare more memory in the manifest, or use less: a larger file may run out.", "أعلن ذاكرة أكبر في البيان، أو قلّل الاستخدام: قد تنفد على ملف أكبر."),
    evidence: l("The peak", "الذروة"),
    ...refused(
      l("Close to its memory limit", "قريبة من حدّ ذاكرتها"),
      l("The run used over 80% of the memory the plugin declares.", "استعمل التشغيل أكثر من 80% من الذاكرة التي تعلنها الإضافة."),
    ),
  },
  plugin_harness_failed: {
    id: "C8",
    todo: l("Try it with mkp test; if that works, submit again and tell the store.", "جرّبها بالأمر mkp test؛ إن عملت فأرسلها مجددًا وأخبر المتجر."),
    evidence: l("The runner's output", "مخرجات المشغّل"),
    ...refused(l("Sandbox run could not start", "تعذّر بدء التشغيل المعزول"), l("The test harness could not run the plugin's stages.", "لم تستطع أداة الاختبار تشغيل مراحل الإضافة.")),
  },
  runner_failed: {
    id: "C8",
    todo: SEND_AGAIN,
    evidence: l("What the runner said", "ما قاله المشغّل"),
    label: l("Runner did not finish", "لم ينتهِ المشغّل"),
    meaning: l("The isolated runner failed before it finished the checks.", "فشل المشغّل المعزول قبل أن ينهي الفحوص."),
    ...STORE_SIDE,
  },
  runner_timeout: {
    id: "C8",
    todo: SEND_AGAIN,
    label: l("Runner took too long", "تأخّر المشغّل"),
    meaning: l("The isolated runner did not report in time.", "لم يرسل المشغّل المعزول تقريره في الوقت."),
    ...STORE_SIDE,
  },

  // C9: changes since the last version
  diff: {
    id: "C9",
    todo: l("Say in the release notes what the new stages are for, or why the package grew.", "اذكر في ملاحظات الإصدار ما المراحل الجديدة، أو لماذا كبرت الحزمة."),
    evidence: l("What changed", "ما تغيّر"),
    label: l("Big change since the last version", "تغيير كبير منذ الإصدار السابق"),
    meaning: l(
      "This version adds stages (new exports), or is over three times the size of the last approved one.",
      "يضيف هذا الإصدار مراحل (تصديرات جديدة)، أو حجمه أكثر من ثلاثة أضعاف آخر إصدار مقبول.",
    ),
    check: l(
      "Read the changes below and the release notes. Approve if the notes explain the new stages or the size. Ask the developer if they do not.",
      "اقرأ التغييرات أدناه وملاحظات الإصدار. اقبل إن شرحت الملاحظات المراحل الجديدة أو الحجم، واسأل المطوّر إن لم تشرحها.",
    ),
    outcome: l("Usually approved when the notes explain it.", "يُقبل غالبًا إن شرحته الملاحظات."),
  },

  // C10: rebuild from source
  rebuild_differs: {
    id: "C10",
    todo: l("Build with the same Rust version as the store (named below), from the same archive, with mkp pack.", "ابنِ بإصدار Rust نفسه الذي يستخدمه المتجر (مذكور أدناه)، من الأرشيف نفسه، بالأمر mkp pack."),
    evidence: l("The digests and the first difference", "البصمات وأول اختلاف"),
    label: l("Rebuilt plugin differs", "الإضافة المُعاد بناؤها مختلفة"),
    meaning: l("The source does not build to the same plugin.wasm as the one submitted.", "لا يُبنى المصدر إلى plugin.wasm نفسه الذي أُرسل."),
    check: l(
      "The submitted plugin may not be what the source says. Ask the developer how it was built (toolchain, flags), or compare the source yourself. Reject (reason: Policy) if they cannot explain it.",
      "قد لا تكون الإضافة المُرسَلة ما يقوله المصدر. اسأل المطوّر كيف بناها (أدوات البناء والخيارات)، أو قارن المصدر بنفسك. وارفض (السبب: السياسة) إن لم يستطع تفسيره.",
    ),
    outcome: l("Asked; approved once the build matches or is explained.", "يُسأل المطوّر، ويُقبل حين يطابق البناء أو يُشرح."),
  },
  rebuild_failed: {
    id: "C10",
    todo: l("Build the archive itself on a clean machine (unpack it, then cargo build --release) and fix what fails.", "ابنِ الأرشيف نفسه على جهاز نظيف (فكّه ثم cargo build --release) وأصلح ما يفشل."),
    evidence: l("The build's output", "مخرجات البناء"),
    label: l("Source did not build", "لم يُبنَ المصدر"),
    meaning: l("The runner could not build the submitted source.", "لم يستطع المشغّل بناء المصدر المُرسَل."),
    check: l(
      "Read the build log in the check's detail. The plugin itself may be fine: ask the developer to fix the build, or decide on the other evidence if it is small and clear.",
      "اقرأ سجلّ البناء في تفاصيل الفحص. قد تكون الإضافة نفسها سليمة: اسأل المطوّر أن يصلح البناء، أو قرّر بحسب بقية الأدلة إن كانت صغيرة وواضحة.",
    ),
    outcome: l("Usually asked, then approved once the source builds.", "يُسأل المطوّر غالبًا، ثم تُقبل حين يُبنى المصدر."),
  },
  rebuild_offline: {
    id: "C10",
    todo: l("Make the archive with mkp source, which puts every dependency in it.", "أنشئ الأرشيف بالأمر mkp source، الذي يضمّن كل الاعتماديات."),
    evidence: l("The build's output", "مخرجات البناء"),
    label: l("Build needs the network", "البناء يحتاج الشبكة"),
    meaning: l("The build tried to download something; the runner builds offline.", "حاول البناء تنزيل شيء، والمشغّل يبني دون شبكة."),
    check: l(
      "Not a reason to reject by itself. Ask the developer to vendor their dependencies (cargo vendor) so the next version rebuilds, and decide on the other evidence.",
      "ليس سببًا للرفض وحده. اسأل المطوّر أن يضمّ اعتمادياته (cargo vendor) ليُعاد بناء الإصدار القادم، وقرّر بحسب بقية الأدلة.",
    ),
    outcome: l("Usually approved with a note to the developer.", "يُقبل غالبًا مع ملاحظة للمطوّر."),
  },
  rebuild_no_toolchain: {
    id: "C10",
    todo: l("Nothing to do: a reviewer reads the source, or submit again later.", "لا شيء عليك: يقرأ مراجع المصدر، أو أرسل لاحقًا."),
    label: l("Runner cannot build Rust", "المشغّل لا يبني Rust"),
    meaning: l("The runner had no Rust toolchain, so the rebuild was not tried.", "لم تكن لدى المشغّل أدوات Rust، فلم تُجرَّب إعادة البناء."),
    ...STORE_SIDE,
  },
  rebuild_unsupported: {
    id: "C10",
    todo: l("Nothing to do: a reviewer reads the source instead.", "لا شيء عليك: يقرأ مراجع المصدر بدل ذلك."),
    label: l("Only Rust sources are rebuilt", "لا يُعاد بناء غير مصادر Rust"),
    meaning: l("The source is not a Rust project, so it was not rebuilt.", "المصدر ليس مشروع Rust، فلم يُعَد بناؤه."),
    check: l("Decide on the other checks; read the source if anything else looks off.", "قرّر بحسب بقية الفحوص، واقرأ المصدر إن بدا شيء آخر غريبًا."),
    outcome: l("Approved on the other checks.", "تُقبل بحسب بقية الفحوص."),
  },
  source_unreadable: {
    id: "C10",
    todo: l("Make the archive with mkp source and submit again.", "أنشئ الأرشيف بالأمر mkp source وأرسل مجددًا."),
    evidence: l("What the runner said", "ما قاله المشغّل"),
    label: l("Source archive unreadable", "أرشيف المصدر لا يُقرأ"),
    meaning: l("The runner could not open the source archive.", "لم يستطع المشغّل فتح أرشيف المصدر."),
    check: l("Ask the developer to submit the source again.", "اسأل المطوّر أن يرسل المصدر من جديد."),
    outcome: l("Asked.", "يُسأل المطوّر."),
  },
};

// C12: the flow. Its codes come with their own sentence in both languages (the check's detail);
// these say what each is and what the reviewer does about it.
const FLOW_CHECK: Pick<Guidance, "check" | "outcome"> = {
  check: l(
    "Read the finding in the check's detail and the flow chart. A refusal stops the version: nothing to approve. A warning: approve if the flow still works as the notes describe, or ask the developer.",
    "اقرأ الملاحظة في تفاصيل الفحص ومخطّط التدفق. الرفض يوقف الإصدار فلا شيء لقبوله. أما التنبيه فاقبل إن بقي التدفق يعمل كما تصفه الملاحظات، أو اسأل المطوّر.",
  ),
  outcome: l("A refusal: the developer fixes the flow. A warning: usually approved.", "الرفض: يصلح المطوّر التدفق. التنبيه: يُقبل غالبًا."),
};
const flow = (code: string, label: Lang2, meaning: Lang2, todo: Lang2, evidence?: Lang2) =>
  [code, { id: "C12" as const, label, meaning, ...FLOW_CHECK, todo, ...(evidence ? { evidence } : {}) }] as const;
for (const [code, g] of [
  flow(
    "flow_invalid",
    l("Flow file not valid", "ملف التدفق غير صالح"),
    l("The flow's flow.toml is missing or not valid.", "ملف flow.toml للتدفق مفقود أو غير صالح."),
    FLOW_TODO,
    THE_FINDING,
  ),
  flow(
    "flow_limit",
    l("Flow too large", "التدفق أكبر من المسموح"),
    l("The flow has more stages than a home checks.", "في التدفق مراحل أكثر مما يفحصه الجهاز الرئيسي."),
    FLOW_TODO,
    THE_FINDING,
  ),
  flow(
    "flow_duplicate",
    l("Plugin named twice", "إضافة مذكورة مرتين"),
    l("The flow names the same plugin twice.", "يذكر التدفق الإضافة نفسها مرتين."),
    FLOW_TODO,
    THE_FINDING,
  ),
  flow(
    "flow_not_member",
    l("Not a member of its flow", "ليست عضوًا في تدفقها"),
    l("The plugin, at this version, is not one the flow names.", "الإضافة بهذا الإصدار ليست من التي يذكرها التدفق."),
    FLOW_TODO,
    THE_FINDING,
  ),
  flow(
    "flow_manifest_mismatch",
    l("Member differs from its flow", "العضو يخالف تدفقه"),
    l("A member's manifest says something different from the flow.", "يقول بيان أحد الأعضاء شيئًا يخالف التدفق."),
    FLOW_TODO,
    THE_FINDING,
  ),
  flow(
    "flow_core_edge",
    l("Hooks into Maktaba's own stages", "تتصل بمراحل مكتبة نفسها"),
    l("A stage connects to a stage only Maktaba may use.", "تتصل مرحلة بمرحلة لا يستعملها إلا مكتبة."),
    FLOW_TODO,
    THE_FINDING,
  ),
  flow(
    "flow_foreign_stage",
    l("Uses another plugin's stage", "تستعمل مرحلة إضافة أخرى"),
    l("A stage starts on a stage of a plugin outside the flow.", "تبدأ مرحلة على مرحلة إضافة خارج التدفق."),
    FLOW_TODO,
    THE_FINDING,
  ),
  flow(
    "flow_foreign_event",
    l("Uses another plugin's event", "تستعمل حدث إضافة أخرى"),
    l("A stage listens to an event of a plugin it does not depend on.", "تستمع مرحلة لحدث إضافة لا تعتمد عليها."),
    FLOW_TODO,
    THE_FINDING,
  ),
  flow(
    "flow_unknown_event",
    l("Unknown event", "حدث مجهول"),
    l("A stage listens to an event no plugin publishes.", "تستمع مرحلة لحدث لا تنشره أي إضافة."),
    FLOW_TODO,
    THE_FINDING,
  ),
  flow(
    "flow_subject_mismatch",
    l("Event subject mismatch", "موضوع الحدث لا يطابق"),
    l("A stage and the event it listens to are about different things.", "المرحلة والحدث الذي تستمع إليه عن شيئين مختلفين."),
    FLOW_TODO,
    THE_FINDING,
  ),
  flow(
    "flow_missing_plugin",
    l("A plugin it needs is missing", "إضافة تحتاجها مفقودة"),
    l("A plugin the flow depends on is not in the store at an accepted version.", "إضافة يعتمد عليها التدفق ليست في المتجر بإصدار مقبول."),
    l("Submit that plugin with the flow, or change the version range in flow.toml.", "أرسل تلك الإضافة مع التدفق، أو غيّر نطاق الإصدار في flow.toml."),
    l("The plugin and version", "الإضافة والإصدار"),
  ),
  flow(
    "flow_cycle",
    l("Stages run in a circle", "مراحل تدور في حلقة"),
    l("The stages trigger each other in a loop.", "تُطلق المراحل بعضها بعضًا في حلقة."),
    l("Break the circle in flow.toml: one of the triggers must go.", "اكسر الحلقة في flow.toml: يجب حذف أحد المشغّلات."),
    l("The circle", "الحلقة"),
  ),
  flow(
    "flow_too_deep",
    l("Chain too long", "سلسلة أطول من المسموح"),
    l("A chain of stages is longer than the 16-hop limit.", "سلسلة مراحل أطول من حدّ القفزات الست عشرة."),
    FLOW_TODO,
    THE_FINDING,
  ),
  flow(
    "flow_member_refused",
    l("Another member was refused", "رُفض عضو آخر"),
    l("Another plugin of the same flow was refused, so this one cannot go out alone.", "رُفضت إضافة أخرى من التدفق نفسه، فلا يمكن نشر هذه وحدها."),
    l("Open that plugin's submission, fix it, and submit the flow again.", "افتح إرسال تلك الإضافة وأصلحها، ثم أرسل التدفق مجددًا."),
    l("Which plugin", "الإضافة"),
  ),
]) {
  CODES[code] = g;
}

// ---- the reasons -----------------------------------------------------------------------

export const REASONS: Record<string, Guidance> = {
  first_version: {
    label: l("First version", "إصدار أول"),
    meaning: l(
      "The plugin has never been in the store, and every first version is read by a person.",
      "لم تكن الإضافة في المتجر من قبل، وكل إصدار أول يقرؤه شخص.",
    ),
    check: l(
      "Read the notes and the manifest: does the plugin do what it says, with only the access it needs? Read its name and texts. For Maktaba's own plugins, check it is the release you expect.",
      "اقرأ الملاحظات والبيان: هل تفعل الإضافة ما تقول، بالوصول الذي تحتاجه فقط؟ واقرأ اسمها ونصوصها. وفي إضافات مكتبة نفسها، تأكّد أنه الإصدار المنتظر.",
    ),
    outcome: l("Usually approved.", "يُقبل غالبًا."),
  },
  new_capability: {
    label: l("Asks for new access", "تطلب وصولًا جديدًا"),
    meaning: l(
      "This version asks for a capability the last approved version did not have.",
      "يطلب هذا الإصدار صلاحية لم تكن في آخر إصدار مقبول.",
    ),
    check: l(
      "Read each new capability below and what it allows. Approve if the release notes explain why the plugin now needs it. Reject (reason: Asks for more than it needs) if they do not, or ask the developer.",
      "اقرأ كل صلاحية جديدة أدناه وما تسمح به. اقبل إن شرحت ملاحظات الإصدار لماذا تحتاجها الإضافة الآن. وارفض (السبب: تطلب أكثر مما تحتاج) إن لم تشرح، أو اسأل المطوّر.",
    ),
    outcome: l("Approved when the notes explain it.", "يُقبل إن شرحته الملاحظات."),
  },
  new_panel: {
    label: l("Adds a screen", "تضيف شاشة"),
    meaning: l("This version adds a panel: a screen of its own in the app.", "يضيف هذا الإصدار لوحة: شاشة خاصة به في التطبيق."),
    check: l(
      "Read the panel's name below and the notes. Approve if the screen fits what the plugin does; open the source if it shows content from the web.",
      "اقرأ اسم اللوحة أدناه والملاحظات. اقبل إن ناسبت الشاشة ما تفعله الإضافة، وافتح المصدر إن كانت تعرض محتوى من الويب.",
    ),
    outcome: l("Usually approved.", "يُقبل غالبًا."),
  },
  plugin_data_read: {
    label: l("Reads another plugin's data", "تقرأ بيانات إضافة أخرى"),
    meaning: l("It asks to read the data another plugin keeps.", "تطلب قراءة البيانات التي تحفظها إضافة أخرى."),
    check: l(
      "See whose data, below, and the reason the developer gives. Approve if the two plugins belong together (the same developer, or a documented integration). Reject (reason: Asks for more than it needs) otherwise.",
      "انظر بيانات أي إضافة، أدناه، والسبب الذي يذكره المطوّر. اقبل إن كانت الإضافتان متلازمتين (المطوّر نفسه، أو تكامل موثّق). وارفض (السبب: تطلب أكثر مما تحتاج) إن لم تكونا.",
    ),
    outcome: l("Approved when the plugins belong together.", "يُقبل إن كانت الإضافتان متلازمتين."),
  },
  trusted_changed: {
    label: l("Trusted settings changed", "تغيّرت الإعدادات الموثوقة"),
    meaning: l(
      "The manifest's [trusted] table changed: what a native Maktaba plugin may run on the home server.",
      "تغيّر جدول [trusted] في البيان: ما يحق لإضافة مكتبة الأصلية تشغيله على الخادم المنزلي.",
    ),
    check: l(
      "Compare the [trusted] table in the manifest below with the last version. Approve only if the change is expected for this release.",
      "قارن جدول [trusted] في البيان أدناه بالإصدار السابق. ولا تقبل إلا إن كان التغيير متوقّعًا لهذا الإصدار.",
    ),
    outcome: l("Approved when expected; otherwise asked.", "يُقبل إن كان متوقّعًا، وإلا يُسأل عنه."),
  },
  open_report: {
    label: l("Has an open report", "عليها بلاغ مفتوح"),
    meaning: l(
      "Someone reported this plugin for malware or misuse of data, and the report is still open.",
      "أبلغ أحدهم عن هذه الإضافة لبرمجية خبيثة أو إساءة استخدام البيانات، والبلاغ ما زال مفتوحًا.",
    ),
    check: l(
      "Read the report in Reports first. Approve only if the report is resolved, or does not concern this version.",
      "اقرأ البلاغ في «البلاغات» أولًا. ولا تقبل إلا إن حُلّ البلاغ، أو لم يكن يخص هذا الإصدار.",
    ),
    outcome: l("Decided together with the report.", "يُقرَّر مع البلاغ."),
  },
  sampled: {
    label: l("Picked at random", "اختيرت عشوائيًا"),
    meaning: l(
      "A small share of versions is read by a person at random, to keep the automatic checks honest.",
      "يقرأ شخص نسبة صغيرة من الإصدارات عشوائيًا، ليبقى للفحوص الآلية رقيب.",
    ),
    check: l("Nothing in particular was flagged: read the notes, capabilities and checks as usual.", "لم يُعلَّم شيء بعينه: اقرأ الملاحظات والصلاحيات والفحوص كالمعتاد."),
    outcome: l("Usually approved.", "يُقبل غالبًا."),
  },
  runner_unavailable: {
    label: l("Not run in the sandbox", "لم تُشغَّل في البيئة المعزولة"),
    meaning: l(
      "The sandbox run and the rebuild (C8, C10) did not run, so nothing has run the plugin yet.",
      "لم يجرِ التشغيل المعزول ولا إعادة البناء (C8 وC10)، فلم يشغّل الإضافة شيء بعد.",
    ),
    check: l(
      "Read the source and the capabilities with more care, since nothing ran it. Approve if it is small and clear; ask otherwise.",
      "اقرأ المصدر والصلاحيات بعناية أكبر، فلم يشغّلها شيء. اقبل إن كانت صغيرة وواضحة، واسأل إن لم تكن.",
    ),
    outcome: l("Usually approved for small, clear plugins.", "تُقبل غالبًا إن كانت صغيرة وواضحة."),
  },
};

// flagged_c1 … flagged_c12: a check passed with a warning (or, for a release, any warning)
for (const id of CHECK_IDS) {
  const c = CHECKS[id];
  REASONS[`flagged_${id.toLowerCase()}`] = {
    label: l(`${id} warning: ${c.name.en}`, `تنبيه ${id}: ${c.name.ar}`),
    meaning: l(
      `Check ${id} (${c.name.en.toLowerCase()}) passed with a warning, so a person decides.`,
      `نجح الفحص ${id} (${c.name.ar}) مع تنبيه، فيقرّر شخص.`,
    ),
    check: l("Read the warning's own guidance in What to check: it says what to look for.", "اقرأ إرشاد التنبيه نفسه في «ما الذي تتحقق منه»: فهو يقول ما الذي تنظر فيه."),
    outcome: l("Usually approved once the warning is explained.", "يُقبل غالبًا حين يُفهم التنبيه."),
  };
}

// ---- the reasons a reviewer rejects for (web/review.ts REJECT_REASONS) -------------------

/** What the developer is shown for each reason a reviewer can reject a version for. */
export const REJECTIONS: Record<string, { label: Lang2; meaning: Lang2; todo: Lang2 }> = {
  misleading: {
    label: l("Misleading", "مضلّلة"),
    meaning: l(
      "The name, summary or screenshots promise something the plugin does not do, or look like someone else's.",
      "الاسم أو الملخص أو الصور تعد بما لا تفعله الإضافة، أو تشبه عمل غيرك.",
    ),
    todo: l("Describe what the plugin does, in its own name. The reviewer's notes say which part.", "صِف ما تفعله الإضافة باسمها هي. تذكر ملاحظات المراجع أي جزء."),
  },
  does_not_work: {
    label: l("Does not work", "لا تعمل"),
    meaning: l("The reviewer could not get the plugin to do what it says on a real library.", "لم يتمكن المراجع من جعل الإضافة تفعل ما تقوله على مكتبة حقيقية."),
    todo: l(
      "Try it on a home with a library like the one in the notes, fix it, and submit a new version.",
      "جرّبها على منزل بمكتبة كالتي في الملاحظات، وأصلحها، وأرسل إصدارًا جديدًا.",
    ),
  },
  asks_too_much: {
    label: l("Asks for more than it needs", "تطلب أكثر مما تحتاج"),
    meaning: l("The plugin asks for capabilities its features do not need.", "تطلب الإضافة صلاحيات لا تحتاجها ميزاتها."),
    todo: l(
      "Remove the capabilities the notes name, or ask for them in the version that uses them, with the reason in its release notes.",
      "أزل الصلاحيات التي تذكرها الملاحظات، أو اطلبها في الإصدار الذي يستخدمها مع سببها في ملاحظات إصداره.",
    ),
  },
  harmful_outputs: {
    label: l("Harmful outputs", "مخرجات ضارّة"),
    meaning: l(
      "What the plugin writes to a library (tags, texts, files) could harm people or their data.",
      "ما تكتبه الإضافة في المكتبة (وسوم، نصوص، ملفات) قد يضر الناس أو بياناتهم.",
    ),
    todo: l("Change what it writes as the notes say, and test on a copy of a library.", "غيّر ما تكتبه كما تقول الملاحظات، واختبر على نسخة من مكتبة."),
  },
  malware: {
    label: l("Malware", "برمجية خبيثة"),
    meaning: l("The reviewer found code that acts against the people who install it.", "وجد المراجع شيفرة تعمل ضد من يثبّتها."),
    todo: l("Remove it. Write to the store if you think this is a mistake.", "أزلها. راسل المتجر إن رأيت في ذلك خطأ."),
  },
  policy: {
    label: l("Against the store's rules", "مخالفة لقواعد المتجر"),
    meaning: l("Something in the plugin or its listing breaks a rule of the store.", "شيء في الإضافة أو في عرضها يخالف قاعدة من قواعد المتجر."),
    todo: l(
      "The reviewer's notes say which rule and where. Change it and submit a new version.",
      "تذكر ملاحظات المراجع القاعدة ومكانها. غيّره وأرسل إصدارًا جديدًا.",
    ),
  },
  strings: {
    label: l("Texts need work", "النصوص تحتاج إلى عمل"),
    meaning: l(
      "A text is missing, unclear, badly translated, or not right in one of the languages.",
      "نص ناقص أو غير واضح أو ترجمته رديئة أو غير سليم في إحدى اللغتين.",
    ),
    todo: l("Fix the texts the notes name in i18n/en.json and i18n/ar.json.", "أصلح النصوص التي تذكرها الملاحظات في i18n/en.json وi18n/ar.json."),
  },
};

// ---- decided without a person -----------------------------------------------------------

/** What the store decides on its own about a version that waited (web/supersede.ts). */
export const OUTCOMES: Record<string, Guidance> = {
  superseded: {
    label: l("Replaced by a newer version", "استُبدل بإصدار أحدث"),
    meaning: l(
      "A newer version of the same plugin passed its checks while this one waited, so this one is no longer decided: the queue shows the newer one only, and nobody is emailed.",
      "اجتاز إصدار أحدث من الإضافة نفسها فحوصه بينما كان هذا ينتظر، فلم يعد هذا ينتظر قرارًا: تعرض القائمة الأحدث وحده، ولا تُرسل رسالة إلى أحد.",
    ),
    check: l(
      "Review the newer version instead. Its page lists the versions it replaced, with any question you had asked and its answer. A broken newer upload replaces nothing, an approved or published version is never replaced, and a flow's members are replaced only together.",
      "راجع الإصدار الأحدث بدلًا منه. تذكر صفحته الإصدارات التي استبدلها، مع أي سؤال طرحته وجوابه. والرفع الأحدث المعطوب لا يستبدل شيئًا، ولا يُستبدل إصدار مقبول أو منشور، ولا تُستبدل أعضاء التدفق إلا معًا.",
    ),
    outcome: l("Nothing to decide: the newer version is decided in its place.", "لا شيء يُقرَّر: يُقرَّر الإصدار الأحدث مكانه."),
  },
};

export const outcomeGuide = (key: string): Guidance | undefined => (Object.hasOwn(OUTCOMES, key) ? OUTCOMES[key] : undefined);

// ---- lookups ---------------------------------------------------------------------------

export const codeGuide = (code: string | undefined): CodeGuide | undefined =>
  code && Object.hasOwn(CODES, code) ? CODES[code] : undefined;

export const rejectionGuide = (reason: string) => (Object.hasOwn(REJECTIONS, reason) ? REJECTIONS[reason] : undefined);

export const reasonGuide = (reason: string): Guidance | undefined => (Object.hasOwn(REASONS, reason) ? REASONS[reason] : undefined);

/** A guide anchor's id: the page's #code-… or #reason-… */
export const anchorFor = (kind: "code" | "reason" | "outcome", key: string) => `${kind}-${key.replace(/[^a-z0-9_-]/gi, "_")}`;

/** One thing a version waits on, for the queue's pills and the "What to check" box. */
export interface WhyItem {
  kind: "code" | "reason";
  key: string;
  /** the check it comes from, for a code */
  check?: CheckId;
  guide?: Guidance;
}

/**
 * Why a version is with a person, without repeats: each reason, and each warning ("C6:strings_link")
 * as its code. A flagged_cX reason is the warning itself, so the code stands in for it.
 */
export function whyItems(reasons: string[], flags: string[]): WhyItem[] {
  const out: WhyItem[] = [];
  const codes = flags.map((f) => {
    const [id, code] = f.includes(":") ? [f.slice(0, f.indexOf(":")), f.slice(f.indexOf(":") + 1)] : ["", f];
    return { id, code };
  });
  const flaggedIds = new Set(codes.map((c) => `flagged_${c.id.toLowerCase()}`));
  for (const r of reasons) {
    if (flaggedIds.has(r)) continue;
    if (out.some((x) => x.kind === "reason" && x.key === r)) continue;
    out.push({ kind: "reason", key: r, guide: reasonGuide(r) });
  }
  for (const c of codes) {
    if (out.some((x) => x.kind === "code" && x.key === c.code)) continue;
    const g = codeGuide(c.code);
    out.push({ kind: "code", key: c.code, check: g?.id ?? ((CHECK_IDS as readonly string[]).includes(c.id) ? (c.id as CheckId) : undefined), guide: g });
  }
  return out;
}
