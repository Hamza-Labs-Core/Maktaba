import Foundation

/// The words of the home picker, signing in and approving a sign-in, in English and Arabic
/// with the web's terms (a home is "الجهاز الرئيسي"), as `PermissionsStrings`: kept here
/// rather than in a string catalog, which a package uses only in the languages the app lists.
public struct ConnectStrings: Sendable {
    public typealias Language = PermissionsStrings.Language

    public let language: Language

    public init(_ language: Language) { self.language = language }

    /// Arabic when it is the person's first language, else English.
    public static func forPreferredLanguages(_ preferred: [String] = Locale.preferredLanguages) -> ConnectStrings {
        ConnectStrings(PermissionsStrings.forPreferredLanguages(preferred).language)
    }

    public var isRightToLeft: Bool { language == .ar }
    public var locale: Locale { AppLanguage.westernDigits(Locale(identifier: language.rawValue)) }

    public func text(_ key: Key, _ args: String...) -> String {
        var s = (language == .ar ? Self.ar : Self.en)[key] ?? Self.en[key] ?? key.rawValue
        for a in args {
            if let r = s.range(of: "%@") { s.replaceSubrange(r, with: a) }
        }
        return s
    }

    /// Why signing in by password did not work: the home's 401 is a wrong username or
    /// password here (not a sign-in that ended); anything else is said as every screen says it.
    public func signInProblem(_ error: Error) -> String {
        if case .status(401, _, _)? = error as? APIError { return text(.wrongPassword) }
        return HomeFailure(error).message(ErrorStrings(language))
    }

    public enum Key: String, CaseIterable, Sendable {
        // the home picker
        case onThisNetwork, searching, onThisNetworkHint
        case recentHomes, rename, remove, renameTitle, renameHint, save, cancel
        case byAddress, addressPlaceholder, addressHint, connect, connecting
        case scanQR, scanHint
        case notAnAddress, unreachable, notAHome, otherHome, needsHTTPS, untrusted
        // a home's code (story 35.17)
        case trustTitle, trustTitleChanged, trustBody, trustBodyChanged, trustWhere, trustMatches
        // scanning
        case scanTitle, scanUnsupported, cameraDenied, openSettings, notAHomeCode, notASignInCode
        // signing in
        case signInTitle, byPassword, byCode, username, password, signIn, homes, wrongPassword
        case codeIntro, codeOrOpen, waiting, codeChangesIn, codeUnsupported, qrLabel
        case lookedUp, newCode
        // approving
        case approveMenu, approveTitle, approveIntro, codeField, lookUp, scanCode, notACode
        case asking, app, platform, device, deviceName, expires
        case approveWarning, approve, notThis, done
        case unknownOnThisHome, notFound, approved, alreadyApproved, expired
        case confirmSignIn, approveFromHome
        // a device waiting for an approval, on the approver's screen
        case bannerTV, bannerTVUnnamed, bannerDevice, bannerDeviceUnnamed, enterCode, dismiss
        case anotherDevice, code
        case linkTitle, linkMessage
        // through Maktaba Cloud (story 42.7)
        case throughCloud, throughCloudHint, cloudSignInTitle, email, cloudIntro
        case advanced, cloudAddress, cloudAddressHint, useStandard, notACloudAddress
        case signedInAs, yourHomes, online, offline, notLinked, notLinkedHint, noCloudHomes
        case refresh, manageAccount, cloudSignOut, close, signingInTo
        case cloudWrongCredentials, cloudTooMany, cloudTooManyLater, cloudSignedOut, cloudNotLinked
        case cloudUnreachable, cloudRefused, cloudEmailNotVerified, cloudOther
        // story 50.13: the cloud down
        case cloudHomesSaved, cloudHomesSavedOld, cloudSignInCloudDown
        case homeRefusedCloud, homeLocked, homeMustChangePassword, homeNotInCloud, homeOther
        // story 58.01: the app and the home too far apart
        case compatUpdateHomeTitle, compatUpdateHomeAdmin, compatUpdateHomeViewer, compatHomeVersion
        case compatUpdateAppTitle, compatUpdateAppWhy, compatUpdateAppApple, compatUpdateAppTV
        // story 58.03: a TV's code from Maktaba Cloud, and the apps signed in by a code
        case approveCloudConfirm, approveCloudConfirmNoCountry, approveCloudNeedsRemote, approveCloudDone
        case appSignInsTitle, appSignInsHint, appSignInViaCloudCode, appSignOut, appSignInLastUsed
    }

    static let en: [Key: String] = [
        .compatUpdateHomeTitle: "This home needs an update",
        .compatUpdateHomeAdmin: "Update Maktaba on %@ in Admin → Updates, then come back.",
        .compatUpdateHomeViewer: "Ask the person who runs %@ to update Maktaba.",
        .compatHomeVersion: "%@ runs Maktaba %@.",
        .compatUpdateAppTitle: "Update this app",
        .compatUpdateAppWhy: "%@ no longer works with this version of the app.",
        .compatUpdateAppApple: "Open the App Store, find Maktaba and choose Update.",
        .compatUpdateAppTV: "Open the App Store on this Apple TV, find Maktaba and choose Update.",
        .onThisNetwork: "On this network",
        .searching: "Looking for homes on this network…",
        .onThisNetworkHint: "A home on this Wi-Fi or Ethernet shows here. Not there? Type its address or scan its QR code.",
        .recentHomes: "Recent homes",
        .rename: "Rename",
        .remove: "Remove",
        .renameTitle: "Rename home",
        .renameHint: "Leave it empty to use the home's own name.",
        .save: "Save",
        .cancel: "Cancel",
        .byAddress: "By address",
        .addressPlaceholder: "Address, like 192.168.1.20:8088",
        .addressHint: "The address you open Maktaba at in a browser. A maktaba:// link the home shared works too.",
        .connect: "Connect",
        .connecting: "Connecting…",
        .scanQR: "Scan a QR code",
        .scanHint: "Scan the QR code your home shows to connect an app.",
        .notAnAddress: "That is not a home's address.",
        .unreachable: "Could not reach the home: %@",
        .notAHome: "Something answered at that address, but it is not a Maktaba home.",
        .otherHome: "That address answers for another home than the one in the link.",
        .needsHTTPS: "This home does not speak HTTPS yet. Update the home to connect securely.",
        .untrusted: "The home's code was not confirmed, so the app did not connect.",
        .trustTitle: "Check this home's code",
        .trustTitleChanged: "This home's identity changed",
        .trustBody: "Maktaba encrypts everything between this app and your home. Check that this code is the one your home shows, so you know you reached it and no other.",
        .trustBodyChanged: "The home at this address now has another identity. That happens after a new home was set up there without its backup; it can also mean another device is pretending to be your home. Trust it only if the code matches.",
        .trustWhere: "On the home: Account menu → Connect an app → This home's code.",
        .trustMatches: "It matches",
        .scanTitle: "Scan a QR code",
        .scanUnsupported: "This device can't scan codes. Type it instead.",
        .cameraDenied: "The camera is not allowed for this app. Turn it on in Settings, or type it instead.",
        .openSettings: "Open Settings",
        .notAHomeCode: "That QR code is not a Maktaba home's.",
        .notASignInCode: "That QR code is not a sign-in code.",
        .signInTitle: "Sign in",
        .byPassword: "Username & password",
        .byCode: "With a code",
        .username: "Username",
        .password: "Password",
        .signIn: "Sign in",
        .wrongPassword: "That username or password is not right.",
        .homes: "Homes",
        .codeIntro: "To sign in, approve this device from your phone: in Maktaba Remote tap “%@” at the top, or in Maktaba Player open Profile and tap “%@”. On an older app it is “Approve a sign-in” under the person icon. Type this code, or scan the QR code.",
        .codeOrOpen: "Or open this page there:",
        .waiting: "Waiting for approval…",
        .codeChangesIn: "A new code in %@",
        .codeUnsupported: "This home signs in with a username and password only.",
        .qrLabel: "QR code of the sign-in page",
        .lookedUp: "Your phone found this device — tap Approve on it.",
        .newCode: "Get a new code",
        .approveMenu: "Approve a TV or device",
        .approveTitle: "Approve a TV or device",
        .approveIntro: "Type the 8-character code your TV shows, or scan its QR code.",
        .codeField: "Code, like ABCD-1234",
        .lookUp: "Continue",
        .scanCode: "Scan its QR code",
        .notACode: "That is not a sign-in code: eight letters and digits, like ABCD-1234.",
        .asking: "What is asking",
        .app: "App",
        .platform: "System",
        .device: "Device",
        .deviceName: "Name",
        .expires: "Code expires",
        .approveWarning: "Approve only a device you have in front of you. It will be signed in as %@, and can do what %@ can.",
        .approve: "Approve",
        .notThis: "Not this one",
        .done: "Done",
        .unknownOnThisHome: "This home can't say what is asking. Approve only if this code is on a device in front of you right now.",
        .notFound: "That code has expired or is wrong. Ask the TV for a new one.",
        .approved: "%@ is signed in.",
        .alreadyApproved: "That code was approved already.",
        .expired: "That code has expired or is wrong. Ask the TV for a new one.",
        .confirmSignIn: "Sign in %@ as %@?",
        .approveFromHome: "Approve from home: connect to your home's network first.",
        .bannerTV: "A TV is asking to sign in: %@. Approve it by typing the code it shows.",
        .bannerTVUnnamed: "A TV is asking to sign in. Approve it by typing the code it shows.",
        .bannerDevice: "A device is asking to sign in: %@. Approve it by typing the code it shows.",
        .bannerDeviceUnnamed: "A device is asking to sign in. Approve it by typing the code it shows.",
        .enterCode: "Enter code",
        .dismiss: "Dismiss",
        .anotherDevice: "The device",
        .code: "Code",
        .linkTitle: "Connect to this home?",
        .linkMessage: "A link asks to open the home “%@” at %@. Connect only if you trust where the link came from; you sign in there yourself.",
        .throughCloud: "Through Maktaba Cloud",
        .throughCloudHint: "Away from home, or a home on another network: sign in with your Maktaba Cloud account and pick a home linked to it.",
        .cloudSignInTitle: "Sign in to Maktaba Cloud",
        .email: "Email",
        .cloudIntro: "Your Maktaba Cloud account lists the homes linked to it. Each home decides what you can do there.",
        .advanced: "Advanced",
        .cloudAddress: "Maktaba Cloud address",
        .cloudAddressHint: "Change it only to reach a test or self-hosted Maktaba Cloud. Empty: %@.",
        .useStandard: "Use the standard address",
        .notACloudAddress: "That is not an address.",
        .signedInAs: "Signed in to Maktaba Cloud as %@",
        .yourHomes: "Your homes",
        .online: "Online",
        .offline: "Offline",
        .notLinked: "Not linked to your account",
        .notLinkedHint: "To sign in to a home that is not linked: open the home in a browser, sign in there, and link your Maktaba Cloud account on its Account page (Linked accounts). Owning a home in Maktaba Cloud is not an account in it.",
        .noCloudHomes: "No home is linked to this Maktaba Cloud account yet.",
        .refresh: "Refresh",
        .manageAccount: "Manage or delete account",
        .cloudSignOut: "Sign out of Maktaba Cloud",
        .close: "Close",
        .signingInTo: "Signing in to %@…",
        .cloudWrongCredentials: "Wrong email or password.",
        .cloudTooMany: "Too many attempts. Try again in %@ seconds.",
        .cloudTooManyLater: "Too many attempts. Try again later.",
        .cloudSignedOut: "Your Maktaba Cloud sign-in has ended. Sign in again.",
        .cloudNotLinked: "This home is not linked to your Maktaba Cloud account.",
        .cloudUnreachable: "Could not reach Maktaba Cloud: %@",
        .cloudHomesSaved: "Maktaba Cloud can't be reached. Showing your homes from %@.",
        .cloudHomesSavedOld: "This list is more than 30 days old. Some addresses may have changed.",
        .cloudSignInCloudDown: "Signing in with Maktaba Cloud isn't working right now. Sign in to your home with its username and password, or with a code.",
        .cloudRefused: "Maktaba Cloud refused: %@",
        .cloudEmailNotVerified: "Confirm your email address first: Maktaba Cloud sent you a link.",
        .cloudOther: "Maktaba Cloud answered %@.",
        .homeRefusedCloud: "The home refused the sign-in through Maktaba Cloud. The link may have been removed: sign in to the home another way, or ask its admin.",
        .homeLocked: "Your account on this home is locked for now. Try again later.",
        .homeMustChangePassword: "The home asks you to change your password first. Sign in to it in a browser, change it, then try again.",
        .homeNotInCloud: "This home is not connected to Maktaba Cloud.",
        .homeOther: "The home answered %@.",
        .approveCloudConfirm: "Is this your TV? %@, in %@.",
        .approveCloudConfirmNoCountry: "Is this your TV? %@.",
        .approveCloudNeedsRemote: "A code from Maktaba Cloud needs remote access turned on for this home. Use the code from the home instead.",
        .approveCloudDone: "Approved. The TV is signing in.",
        .appSignInsTitle: "App sign-ins",
        .appSignInsHint: "TVs and apps signed in to the home as you with a code. Sign out any you do not recognise.",
        .appSignInViaCloudCode: "%@ TV, via Maktaba Cloud code",
        .appSignOut: "Sign out",
        .appSignInLastUsed: "last used %@",
    ]

    static let ar: [Key: String] = [
        .compatUpdateHomeTitle: "يحتاج هذا الجهاز الرئيسي إلى تحديث",
        .compatUpdateHomeAdmin: "حدِّث مكتبة على %@ من الإدارة ← التحديثات، ثم عُد.",
        .compatUpdateHomeViewer: "اطلب من مسؤول %@ تحديث مكتبة.",
        .compatHomeVersion: "يعمل %@ بإصدار مكتبة %@.",
        .compatUpdateAppTitle: "حدِّث هذا التطبيق",
        .compatUpdateAppWhy: "لم يعد %@ يعمل مع هذا الإصدار من التطبيق.",
        .compatUpdateAppApple: "افتح App Store، وابحث عن مكتبة واختر «تحديث».",
        .compatUpdateAppTV: "افتح App Store على جهاز Apple TV هذا، وابحث عن مكتبة واختر «تحديث».",
        .onThisNetwork: "على هذه الشبكة",
        .searching: "جارٍ البحث عن أجهزة رئيسية على هذه الشبكة…",
        .onThisNetworkHint: "يظهر هنا الجهاز الرئيسي الموجود على شبكة Wi-Fi أو Ethernet هذه. لا تجده؟ اكتب عنوانه أو امسح رمز QR الخاص به.",
        .recentHomes: "الأجهزة الرئيسية الأخيرة",
        .rename: "إعادة التسمية",
        .remove: "إزالة",
        .renameTitle: "إعادة تسمية الجهاز الرئيسي",
        .renameHint: "اتركه فارغًا لاستخدام اسم الجهاز الرئيسي نفسه.",
        .save: "حفظ",
        .cancel: "إلغاء",
        .byAddress: "بالعنوان",
        .addressPlaceholder: "العنوان، مثل 192.168.1.20:8088",
        .addressHint: "العنوان الذي تفتح به مكتبة في المتصفح. يصلح أيضًا رابط maktaba:// شاركه الجهاز الرئيسي.",
        .connect: "اتصال",
        .connecting: "جارٍ الاتصال…",
        .scanQR: "مسح رمز QR",
        .scanHint: "امسح رمز QR الذي يعرضه جهازك الرئيسي لربط تطبيق.",
        .notAnAddress: "هذا ليس عنوان جهاز رئيسي.",
        .unreachable: "تعذّر الوصول إلى الجهاز الرئيسي: %@",
        .notAHome: "أجاب شيء ما على هذا العنوان، لكنه ليس جهاز مكتبة رئيسيًا.",
        .otherHome: "هذا العنوان يجيب عن جهاز رئيسي غير الذي في الرابط.",
        .needsHTTPS: "لا يتحدث هذا الجهاز الرئيسي HTTPS بعد. حدّث الجهاز الرئيسي ليتصل بأمان.",
        .untrusted: "لم يُؤكَّد رمز الجهاز الرئيسي، فلم يتصل التطبيق.",
        .trustTitle: "تحقّق من رمز هذا الجهاز الرئيسي",
        .trustTitleChanged: "تغيّرت هوية هذا الجهاز الرئيسي",
        .trustBody: "تشفّر مكتبة كل ما بين هذا التطبيق وجهازك الرئيسي. تحقّق من أن هذا الرمز هو الذي يعرضه جهازك الرئيسي، لتعرف أنك وصلت إليه دون غيره.",
        .trustBodyChanged: "صارت للجهاز الرئيسي على هذا العنوان هوية أخرى. يحدث ذلك بعد إعداد جهاز رئيسي جديد هناك دون نسخته الاحتياطية؛ وقد يعني أيضًا أن جهازًا آخر ينتحل صفة جهازك الرئيسي. لا تثق به إلا إذا طابق الرمز.",
        .trustWhere: "على الجهاز الرئيسي: قائمة الحساب ← ربط تطبيق ← رمز هذا الجهاز الرئيسي.",
        .trustMatches: "إنه مطابق",
        .scanTitle: "مسح رمز QR",
        .scanUnsupported: "لا يستطيع هذا الجهاز مسح الرموز. اكتبه بدلًا من ذلك.",
        .cameraDenied: "الكاميرا غير مسموحة لهذا التطبيق. فعّلها من الإعدادات، أو اكتبه بدلًا من ذلك.",
        .openSettings: "فتح الإعدادات",
        .notAHomeCode: "رمز QR هذا ليس لجهاز مكتبة رئيسي.",
        .notASignInCode: "رمز QR هذا ليس رمز تسجيل دخول.",
        .signInTitle: "تسجيل الدخول",
        .byPassword: "اسم المستخدم وكلمة المرور",
        .byCode: "برمز",
        .username: "اسم المستخدم",
        .password: "كلمة المرور",
        .signIn: "تسجيل الدخول",
        .wrongPassword: "اسم المستخدم أو كلمة المرور غير صحيحة.",
        .homes: "الأجهزة الرئيسية",
        .codeIntro: "لتسجيل الدخول، وافق على هذا الجهاز من هاتفك: في Maktaba Remote اضغط «%@» في الأعلى، أو في Maktaba Player افتح «الملف الشخصي» واضغط «%@». في التطبيقات الأقدم يكون الخيار «الموافقة على تسجيل دخول» تحت أيقونة الشخص. اكتب هذا الرمز، أو امسح رمز QR.",
        .codeOrOpen: "أو افتح هذه الصفحة هناك:",
        .waiting: "في انتظار الموافقة…",
        .codeChangesIn: "رمز جديد بعد %@",
        .codeUnsupported: "يسجّل هذا الجهاز الرئيسي الدخول باسم المستخدم وكلمة المرور فقط.",
        .qrLabel: "رمز QR لصفحة تسجيل الدخول",
        .lookedUp: "عثر هاتفك على هذا الجهاز — اضغط «موافقة» عليه.",
        .newCode: "احصل على رمز جديد",
        .approveMenu: "الموافقة على تلفاز أو جهاز",
        .approveTitle: "الموافقة على تلفاز أو جهاز",
        .approveIntro: "اكتب الرمز المكوّن من 8 خانات الذي يعرضه التلفاز، أو امسح رمز QR الخاص به.",
        .codeField: "الرمز، مثل ABCD-1234",
        .lookUp: "متابعة",
        .scanCode: "مسح رمز QR الخاص به",
        .notACode: "هذا ليس رمز تسجيل دخول: ثمانية أحرف وأرقام، مثل ABCD-1234.",
        .asking: "ما الذي يطلب",
        .app: "التطبيق",
        .platform: "النظام",
        .device: "الجهاز",
        .deviceName: "الاسم",
        .expires: "ينتهي الرمز",
        .approveWarning: "وافق فقط على جهاز أمامك. سيُسجَّل دخوله باسم %@، ويستطيع ما يستطيعه %@.",
        .approve: "موافقة",
        .notThis: "ليس هذا",
        .done: "تم",
        .unknownOnThisHome: "لا يستطيع هذا الجهاز الرئيسي أن يخبرك بما يطلب. وافق فقط إن كان هذا الرمز على جهاز أمامك الآن.",
        .notFound: "انتهت صلاحية هذا الرمز أو أنه غير صحيح. اطلب رمزًا جديدًا من التلفاز.",
        .approved: "تم تسجيل دخول %@.",
        .alreadyApproved: "تمت الموافقة على هذا الرمز من قبل.",
        .expired: "انتهت صلاحية هذا الرمز أو أنه غير صحيح. اطلب رمزًا جديدًا من التلفاز.",
        .confirmSignIn: "تسجيل دخول %@ باسم %@؟",
        .approveFromHome: "وافق من المنزل: اتصل بشبكة منزلك أولًا.",
        .bannerTV: "تلفاز يطلب تسجيل الدخول: %@. وافق عليه بكتابة الرمز الذي يعرضه.",
        .bannerTVUnnamed: "تلفاز يطلب تسجيل الدخول. وافق عليه بكتابة الرمز الذي يعرضه.",
        .bannerDevice: "جهاز يطلب تسجيل الدخول: %@. وافق عليه بكتابة الرمز الذي يعرضه.",
        .bannerDeviceUnnamed: "جهاز يطلب تسجيل الدخول. وافق عليه بكتابة الرمز الذي يعرضه.",
        .enterCode: "أدخل الرمز",
        .dismiss: "إخفاء",
        .anotherDevice: "الجهاز",
        .code: "الرمز",
        .linkTitle: "الاتصال بهذا الجهاز الرئيسي؟",
        .linkMessage: "يطلب رابط فتح الجهاز الرئيسي «%@» على %@. اتصل فقط إن كنت تثق بمصدر الرابط؛ وستسجّل الدخول هناك بنفسك.",
        .throughCloud: "عبر Maktaba Cloud",
        .throughCloudHint: "بعيدًا عن المنزل، أو جهاز رئيسي على شبكة أخرى: سجّل الدخول بحساب Maktaba Cloud واختر جهازًا رئيسيًا مرتبطًا به.",
        .cloudSignInTitle: "تسجيل الدخول إلى Maktaba Cloud",
        .email: "البريد الإلكتروني",
        .cloudIntro: "يعرض حسابك في Maktaba Cloud الأجهزة الرئيسية المرتبطة به. وكل جهاز رئيسي يقرّر ما يمكنك فعله فيه.",
        .advanced: "متقدّم",
        .cloudAddress: "عنوان Maktaba Cloud",
        .cloudAddressHint: "غيّره فقط للوصول إلى Maktaba Cloud تجريبي أو مستضاف ذاتيًا. فارغًا: %@.",
        .useStandard: "استخدام العنوان الافتراضي",
        .notACloudAddress: "هذا ليس عنوانًا.",
        .signedInAs: "مسجَّل الدخول إلى Maktaba Cloud باسم %@",
        .yourHomes: "أجهزتك الرئيسية",
        .online: "متصل",
        .offline: "غير متصل",
        .notLinked: "غير مرتبط بحسابك",
        .notLinkedHint: "لتسجيل الدخول إلى جهاز رئيسي غير مرتبط: افتح الجهاز الرئيسي في المتصفح، وسجّل الدخول هناك، واربط حسابك في Maktaba Cloud من صفحة الحساب (الحسابات المرتبطة). امتلاك جهاز رئيسي في Maktaba Cloud لا يعني أن لك حسابًا فيه.",
        .noCloudHomes: "لا يوجد جهاز رئيسي مرتبط بحساب Maktaba Cloud هذا بعد.",
        .refresh: "تحديث",
        .manageAccount: "إدارة الحساب أو حذفه",
        .cloudSignOut: "تسجيل الخروج من Maktaba Cloud",
        .close: "إغلاق",
        .signingInTo: "جارٍ تسجيل الدخول إلى %@…",
        .cloudWrongCredentials: "البريد الإلكتروني أو كلمة المرور غير صحيحة.",
        .cloudTooMany: "محاولات كثيرة جدًا. حاول مرة أخرى بعد %@ ثانية.",
        .cloudTooManyLater: "محاولات كثيرة جدًا. حاول مرة أخرى لاحقًا.",
        .cloudSignedOut: "انتهى تسجيل دخولك إلى Maktaba Cloud. سجّل الدخول مرة أخرى.",
        .cloudNotLinked: "هذا الجهاز الرئيسي غير مرتبط بحسابك في Maktaba Cloud.",
        .cloudUnreachable: "تعذّر الوصول إلى Maktaba Cloud: %@",
        .cloudHomesSaved: "تعذّر الوصول إلى سحابة مكتبة. نعرض أجهزتك الرئيسية كما كانت في %@.",
        .cloudHomesSavedOld: "عمر هذه القائمة أكثر من 30 يومًا، وقد تكون بعض العناوين تغيّرت.",
        .cloudSignInCloudDown: "تسجيل الدخول عبر سحابة مكتبة لا يعمل الآن. سجّل الدخول إلى الجهاز الرئيسي باسم المستخدم وكلمة المرور، أو برمز.",
        .cloudRefused: "رفض Maktaba Cloud: %@",
        .cloudEmailNotVerified: "أكّد بريدك الإلكتروني أولًا: أرسل إليك Maktaba Cloud رابطًا.",
        .cloudOther: "أجاب Maktaba Cloud بـ %@.",
        .homeRefusedCloud: "رفض الجهاز الرئيسي تسجيل الدخول عبر Maktaba Cloud. ربما أُزيل الربط: سجّل الدخول إلى الجهاز الرئيسي بطريقة أخرى، أو اسأل مسؤوله.",
        .homeLocked: "حسابك على هذا الجهاز الرئيسي مقفل حاليًا. حاول مرة أخرى لاحقًا.",
        .homeMustChangePassword: "يطلب الجهاز الرئيسي تغيير كلمة مرورك أولًا. سجّل الدخول إليه في المتصفح وغيّرها، ثم حاول مرة أخرى.",
        .homeNotInCloud: "هذا الجهاز الرئيسي غير متصل بـ Maktaba Cloud.",
        .homeOther: "أجاب الجهاز الرئيسي بـ %@.",
        .approveCloudConfirm: "هل هذا تلفازك؟ %@، في %@.",
        .approveCloudConfirmNoCountry: "هل هذا تلفازك؟ %@.",
        .approveCloudNeedsRemote: "يحتاج الرمز القادم من Maktaba Cloud إلى تفعيل الوصول عن بُعد لهذا المنزل. استخدم رمز المنزل بدلًا منه.",
        .approveCloudDone: "تمت الموافقة. التلفاز يسجّل الدخول الآن.",
        .appSignInsTitle: "عمليات تسجيل دخول التطبيقات",
        .appSignInsHint: "أجهزة التلفاز والتطبيقات التي سجّلت الدخول إلى الجهاز الرئيسي باسمك برمز. سجّل خروج أي منها لا تعرفه.",
        .appSignInViaCloudCode: "تلفاز %@، عبر رمز Maktaba Cloud",
        .appSignOut: "تسجيل الخروج",
        .appSignInLastUsed: "آخر استخدام %@",
    ]

    /// Why an address did not lead to a home.
    public func reach(_ f: ReachFailure) -> String {
        switch f {
        // the app's sentence, not the system's English words for the failure
        case .unreachable: ErrorStrings(language).text(.unreachable)
        case .notAHome: text(.notAHome)
        case .otherHome: text(.otherHome)
        case .needsHTTPS: text(.needsHTTPS)
        case .untrusted: text(.untrusted)
        }
    }

    /// Why signing in through Maktaba Cloud did not work: the cloud's answer, the home's
    /// (`POST /api/auth/cloud`: 401, 423, 403), or no address of the home answering.
    public func cloudProblem(_ error: Error) -> String {
        switch error {
        case let e as CloudError:
            switch e {
            case .wrongCredentials: text(.cloudWrongCredentials)
            case let .tooManyAttempts(after): after.map { text(.cloudTooMany, String($0)) } ?? text(.cloudTooManyLater)
            case .signedOut: text(.cloudSignedOut)
            case .notLinked: text(.cloudNotLinked)
            case let .refused(code, message):
                code == "email_not_verified" ? text(.cloudEmailNotVerified) : text(.cloudRefused, message.isEmpty ? code : message)
            case let .transport(why): text(.cloudUnreachable, why)
            case let .status(code, _): text(.cloudOther, String(code))
            case let .decoding(why): text(.cloudUnreachable, why)
            case .cloudDown: text(.cloudSignInCloudDown)
            }
        case let f as ReachFailure:
            reach(f)
        case let e as APIError:
            switch e {
            case .status(401, _, _), .signedOut: text(.homeRefusedCloud)
            case .status(423, _, _): text(.homeLocked)
            case .status(403, _, _): text(.homeMustChangePassword)
            case .status(404, _, _): text(.homeNotInCloud)
            case let .status(code, _, _): text(.homeOther, String(code))
            case let .transport(why): text(.unreachable, why)
            case .decoding, .notReady: text(.homeOther, "?")
            }
        default:
            error.localizedDescription
        }
    }

    /// What the device signing in by code says (a TV, or any app signing in by code): where
    /// on the phone to approve it, naming the approve button by its own words so the two
    /// cannot drift apart.
    public var codeIntro: String {
        text(.codeIntro, text(.approveMenu), text(.approveMenu))
    }

    /// The banner's sentence for a device waiting for an approval: a TV or another device,
    /// by its name when it has one.
    public func banner(_ r: PendingSignIn) -> String {
        let name = r.deviceLabel ?? r.clientApp.map(appName)
        switch (r.isTV, name) {
        case let (true, name?): return text(.bannerTV, name)
        case (true, nil): return text(.bannerTVUnnamed)
        case let (false, name?): return text(.bannerDevice, name)
        case (false, nil): return text(.bannerDeviceUnnamed)
        }
    }

    /// An app's name from its `X-Maktaba-Client` app (`player`, `remote`, `tv`, `web`).
    public func appName(_ raw: String) -> String {
        switch raw.lowercased() {
        case "player": "Maktaba Player"
        case "remote": "Maktaba Remote"
        case "tv": "Maktaba TV"
        case "web": language == .ar ? "المتصفح" : "Web browser"
        case "desktop": "Maktaba Desktop"
        default: raw
        }
    }
}
