plugins {
    alias(libs.plugins.android.application)
    alias(libs.plugins.kotlin.compose)
    // screenshot tests on the JVM (Robolectric): recordRoborazziDebug writes the references,
    // verifyRoborazziDebug (CI) fails when a screen no longer matches them
    alias(libs.plugins.roborazzi)
}

android {
    namespace = "com.hamzalabs.maktaba.remote"
    compileSdk = 37

    defaultConfig {
        applicationId = "com.hamzalabs.maktaba.remote"
        minSdk = 26
        targetSdk = 37
        versionCode = providers.gradleProperty("maktaba.versionCode").orNull?.toInt() ?: 1
        versionName = providers.gradleProperty("maktaba.versionName").orNull ?: "0.1.0"
        // story 51.11's build switch, read by capabilitiesGate(): on unless -Pmaktaba.capabilitiesGate=off
        val capabilitiesGate = providers.gradleProperty("maktaba.capabilitiesGate").orNull.orEmpty()
        require(capabilitiesGate.all { it.isLetterOrDigit() }) { "maktaba.capabilitiesGate is on or off" }
        buildConfigField("String", "CAPABILITIES_GATE", "\"$capabilitiesGate\"")
        // One app for phones, foldables and tablets (one Google Play listing): the layout follows
        // the window, and the device the API is told comes from the screen (ClientHeader.deviceFor).
        // Its name is res/values*/strings.xml's app_name ("Maktaba Remote", «ريموت مكتبة»).
    }

    // Google Play (docs/google-play.md). The release takes its version from the tag
    // (-Pmaktaba.versionName / -Pmaktaba.versionCode, tools/release/play-version.sh) and is signed
    // with the Play upload key only when the environment names it (ANDROID_UPLOAD_KEYSTORE_FILE,
    // ANDROID_UPLOAD_KEY_ALIAS, ANDROID_UPLOAD_KEY_PASSWORD, ANDROID_UPLOAD_STORE_PASSWORD);
    // without it the bundle is unsigned. No key is ever in the repository.
    val uploadStore = providers.environmentVariable("ANDROID_UPLOAD_KEYSTORE_FILE").orNull
    signingConfigs {
        if (!uploadStore.isNullOrBlank()) {
            create("upload") {
                val keyPass = providers.environmentVariable("ANDROID_UPLOAD_KEY_PASSWORD").get()
                storeFile = file(uploadStore)
                storePassword = providers.environmentVariable("ANDROID_UPLOAD_STORE_PASSWORD").orNull
                    ?.takeIf { it.isNotEmpty() } ?: keyPass
                keyAlias = providers.environmentVariable("ANDROID_UPLOAD_KEY_ALIAS").get()
                keyPassword = keyPass
            }
        }
    }

    buildTypes {
        release {
            signingConfig = signingConfigs.findByName("upload")
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
        }
    }

    // English and Arabic: Android's per-app language setting lists both.
    androidResources {
        generateLocaleConfig = true
    }

    buildFeatures {
        compose = true
        buildConfig = true
        resValues = true
    }

    // English and Arabic ship together: a string with no Arabic fails lint (and TranslationsTest).
    lint {
        error += "MissingTranslation"
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    // CI runs the unit tests on the release variant too: the plugin makes them for one build type
    if (providers.gradleProperty("maktaba.releaseTests").isPresent) {
        testBuildType = "release"
    }

    // The screens' tests run on the JVM (Robolectric) against a fake home (MockWebServer): they
    // need the app's resources, and Robolectric's native graphics for the screenshots.
    testOptions {
        unitTests.isIncludeAndroidResources = true
        unitTests.isReturnDefaultValues = true
        unitTests.all { test ->
            test.systemProperty("robolectric.graphicsMode", "NATIVE")
            test.maxHeapSize = "3g"
            // the demo library (story 60.09) the demo screenshots read at test time
            test.inputs.dir(file("../../../tests/fixtures/demo-library")).withPathSensitivity(PathSensitivity.RELATIVE).withPropertyName("demoLibrary")
            // the home's own lists ServerWordsTest and AttentionWordsTest read: a change of one
            // runs the tests again (the check on every pull request is tools/ci/app_words.py)
            test.inputs.files(
                file("../../../pipeline/src/maktaba_pipeline/engine/graph.py"),
                file("../../../pipeline/src/maktaba_pipeline/engine/causes.py"),
                file("../../../api/internal/handlers/queues/causes.go"),
                fileTree("../../../pipeline/src") { include("**/*.py") },
                fileTree("../../../plugins/first-party") { include("*/manifest.toml", "**/*.py") },
            ).withPathSensitivity(PathSensitivity.RELATIVE).withPropertyName("homeLists")
        }
    }
}

// The references live beside the tests and change only in a reviewed PR.
roborazzi {
    outputDir.set(file("src/test/screenshots"))
}

dependencies {
    implementation(project(":core"))
    implementation(libs.adaptive.navigation.suite)

    testImplementation(libs.junit)
    // StringsXml: the tests read the app's English and Arabic as Android does
    testImplementation(testFixtures(project(":client")))
    // the screens on Robolectric against a fake home, and their screenshots (Roborazzi)
    testImplementation(libs.okhttp.mockwebserver)
    testImplementation(platform(libs.compose.bom))
    testImplementation(libs.compose.ui.test.junit4)
    testImplementation(libs.androidx.test.core)
    testImplementation(libs.androidx.test.ext.junit)
    testImplementation(libs.espresso.core)
    testImplementation(libs.robolectric)
    testImplementation(libs.roborazzi)
    testImplementation(libs.roborazzi.compose)
    testImplementation(libs.roborazzi.junit.rule)
    debugImplementation(libs.compose.ui.test.manifest)
    // the release variant's unit tests need its activity too (CI's -Pmaktaba.releaseTests); never
    // in an app that ships
    if (providers.gradleProperty("maktaba.releaseTests").isPresent) {
        releaseImplementation(libs.compose.ui.test.manifest)
    }
}
