package com.hamzalabs.maktaba.desktop

import androidx.compose.ui.unit.LayoutDirection
import com.hamzalabs.maktaba.desktop.shell.featureOffSentence
import com.hamzalabs.maktaba.desktop.shell.featureUnavailableSentence
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

class StringsTest {
    private fun placeholders(s: String) = Regex("""\{\d}""").findAll(s).map { it.value }.toSet()

    @Test
    fun everyStringIsInBothLanguages() {
        assertEquals(Strings.EN.keys, Strings.AR.keys)
        for ((k, en) in Strings.EN) assertEquals(k, placeholders(en), placeholders(Strings.AR.getValue(k)))
    }

    @Test
    fun everyTableHasBothLanguagesWithTheSamePlaceholders() {
        for (part in Strings.parts) {
            assertEquals(part.en.keys, part.ar.keys)
            for ((k, en) in part.en) assertEquals(k, placeholders(en), placeholders(part.ar.getValue(k)))
        }
    }

    @Test
    fun aKeyDefinedTwiceIsAnErrorNamingIt() {
        val a = Strings.Part(mapOf("x.one" to "One"), mapOf("x.one" to "واحد"))
        val b = Strings.Part(mapOf("x.one" to "Again"), mapOf("x.one" to "مجددًا"))
        val e = assertThrows(IllegalStateException::class.java) { Strings.merge(listOf(a, b)) }
        assertTrue(e.message!!, e.message!!.contains("x.one"))
    }

    @Test
    fun everyKnownFeatureHasAnOffAndAnUnavailableSentence() {
        for (lang in Lang.entries) for (f in com.hamzalabs.maktaba.core.api.Feature.known) {
            val t = Texts(lang)
            for (s in listOf(t.featureOffSentence(f), t.featureUnavailableSentence(f))) {
                assertTrue("$lang $f: $s", s.isNotBlank() && !s.startsWith("feature.") && !s.contains("{0}") && !s.contains(f))
            }
        }
        // a feature this app does not know: the general sentence, with its id
        assertEquals("The tea feature is off on this home.", Texts(Lang.En).featureOffSentence("tea"))
    }

    @Test
    fun theHomeIsAlJihazAlRaeesiInEveryNewArabicString() {
        for (part in Strings.parts.drop(1)) for (v in part.ar.values) assertFalse(v, v.contains("الخادم الرئيسي"))
    }

    /** Epic 53's words are in the merged table: the menus and dialogs read them through Texts. */
    @Test
    fun theDiagnosticsWordsAreJoinedInBothLanguages() {
        assertEquals("Send crash reports to Test Home", Texts(Lang.En)["menu.crashReports", "Test Home"])
        assertEquals("إرسال تقارير الأعطال إلى البيت", Texts(Lang.Ar)["menu.crashReports", "البيت"])
        assertEquals("أُرسل إلى البيت (رقم 27)", Texts(Lang.Ar)["report.sentTo", "البيت", 27])
    }

    @Test
    fun arabicIsRightToLeft() {
        assertEquals(LayoutDirection.Rtl, Lang.Ar.direction)
        assertEquals("تسجيل الدخول إلى البيت", Texts(Lang.Ar)["signin.title", "البيت"])
        assertEquals(Lang.Ar, Lang.of("ar"))
        assertEquals(Lang.En, Lang.of("en"))
    }

    @Test
    fun everyErrorKindHasASentence() {
        for (lang in Lang.entries) for (kind in com.hamzalabs.maktaba.core.api.ErrorKind.entries) {
            val s = Texts(lang).sentence(kind)
            assertTrue("$lang $kind: $s", s.isNotBlank() && !s.startsWith("error."))
        }
    }

    @Test
    fun theRelaysRefusalsSayWhatToDo() {
        assertTrue(Texts(Lang.En).sentence(com.hamzalabs.maktaba.core.api.ErrorKind.RelayNeedsPlan).contains("Direct access from the internet is free"))
        assertTrue(Texts(Lang.En).sentence(com.hamzalabs.maktaba.core.api.ErrorKind.RelayStreamLimit).contains("Stop one"))
        assertTrue(Texts(Lang.Ar).sentence(com.hamzalabs.maktaba.core.api.ErrorKind.RelayHomeBusy).startsWith("جهازك الرئيسي مشغول"))
        // Epic 59 story 59.05: the home's transcodes are all taken
        assertTrue(Texts(Lang.En).sentence(com.hamzalabs.maktaba.core.api.ErrorKind.TranscodeBusy).startsWith("Another video is being converted"))
        assertTrue(Texts(Lang.Ar).sentence(com.hamzalabs.maktaba.core.api.ErrorKind.TranscodeBusy).startsWith("يجري تحويل فيديو آخر"))
    }

    @Test
    fun saysWhichAppItIs() {
        assertEquals("player/0.3.35 (windows; desktop)", clientHeader("0.3.35", "Windows 11"))
        assertEquals("player/0.3.35 (linux; desktop)", clientHeader("0.3.35", "Linux"))
    }

    @Test
    fun readsWhatThePersonTyped() {
        assertEquals(listOf("https://192.168.1.5:8088"), linkFor("192.168.1.5:8088")?.urls)
        assertEquals(
            listOf("https://10.0.0.2:8088"),
            linkFor("maktaba://connect?id=x&n=Kitchen&u=http%3A%2F%2F10.0.0.2%3A8088")?.urls,
        )
        assertEquals(null, linkFor("   "))
    }

    // story 35.17: why no home was reached says a home without HTTPS, or a code not confirmed
    @Test
    fun aHomeNotReachedSaysWhy() {
        val at = listOf("https://192.0.2.9:8088")
        for (lang in Lang.entries) {
            val t = Texts(lang)
            val https = t.notAHome(com.hamzalabs.maktaba.core.session.NotAHome(at, "no TLS", com.hamzalabs.maktaba.core.session.FailReason.NeedsHttps))
            val code = t.notAHome(com.hamzalabs.maktaba.core.session.NotAHome(at, "no", com.hamzalabs.maktaba.core.session.FailReason.Untrusted))
            val none = t.notAHome(com.hamzalabs.maktaba.core.session.NotAHome(at, "nothing"))
            assertTrue(https, https.contains("HTTPS") && https.contains("192.0.2.9:8088"))
            assertTrue(code, code.contains("192.0.2.9:8088") && code != none && code != https)
        }
        for (key in listOf("picker.needsHttps", "picker.untrusted", "trust.title", "trust.titleChanged", "trust.body", "trust.bodyChanged", "trust.where", "trust.matches")) {
            assertTrue("$key in English", key in Strings.EN)
            assertTrue("$key in Arabic", key in Strings.AR)
        }
        // the web app's pages, where its menu has them (story 11.15)
        assertTrue(Strings.EN.getValue("trust.where").contains("Account menu → Connect an app → This home's code"))
        assertTrue(Strings.AR.getValue("trust.where").contains("قائمة الحساب ← ربط تطبيق ← رمز هذا الجهاز الرئيسي"))
        assertTrue(Strings.EN.getValue("search.ai.unavailable").contains("Manage → Rules → Tag check"))
        assertTrue(Strings.AR.getValue("search.ai.unavailable").contains("الإدارة ← القواعد ← فحص الوسوم"))
    }

    // story 13.18: the notice when libmpv did not load names why, in both languages
    @Test
    fun theEngineNoticeNamesWhy() {
        for (lang in Lang.entries) {
            val s = Texts(lang)["engine.fallback", "libmpv-2.dll is not in C:\\Maktaba"]
            assertTrue(s, s.contains("libmpv-2.dll is not in") && !s.contains("{0}"))
        }
        // story 13.21: the notice and the Video engine row's Learn more
        assertEquals("Learn more", Texts(Lang.En)["engine.learnMore"])
        assertEquals("اعرف المزيد", Texts(Lang.Ar)["engine.learnMore"])
    }
}
