# المكتبة من سطر الأوامر ومن تطبيق ذكاء اصطناعي

يقرأ الأمران `maktaba-server videos` و`maktaba-server mcp` فيديوهات الجهاز الرئيسي وترجماتها
الموقوتة. كلاهما للقراءة فقط، ويعمل على جهاز الخادم نفسه باسم المستخدم الذي يشغّل مكتبة، ولا يحتاج
أيٌّ منهما إلى رمز وصول. ويرفضهما الجهاز المنضم إلى جهاز رئيسي: شغّلهما على الجهاز الرئيسي.

البرنامج داخل التثبيت. على جهاز Mac:

```sh
alias maktaba-server=/Applications/Maktaba.app/Contents/Resources/server/bin/maktaba-server
```

## من سطر الأوامر

```sh
maktaba-server videos libraries
maktaba-server videos list --library "Lessons" --limit 20
maktaba-server videos show <id>
maktaba-server videos subtitles <id> --format srt
maktaba-server videos search patience
maktaba-server videos export --library "Lessons" --out lessons.jsonl
maktaba-server videos export --library "Lessons" --format srt --out lessons/
```

- يعطي `--json` النتيجة بصيغة JSON مع `libraries` و`list` و`show` و`subtitles` و`search`.
- تختار `--query` و`--library` (اسم المكتبة أو معرّفها) و`--language` فيديوهات `list` و`export`.
- يأخذ `subtitles` الخيارين `--from` و`--to` بالثواني، و`--words` لتوقيت كل كلمة.
- يكتب `export` سطر JSON لكل فيديو، أو ملف ترجمة لكل فيديو له نص مفرّغ. ولا يكتب فوق ملف موجود من دون
  `--force`، الذي يُبقي الملف القديم إلى أن يكتمل الجديد. وتستغرق المكتبة الكبيرة ساعات: صدّرها مكتبةً مكتبة.
- رمز الخروج 0، أو 1 عند الرفض أو الخطأ، أو 3 حين لا يكون الخادم قيد التشغيل.

سطر من تصدير JSON:

```json
{"id": "…", "title": "…", "library_id": "…", "language": "ar", "duration_sec": 606.7,
 "subtitles": [{"start": 0, "end": 1.68, "text": "…"}]}
```

## من تطبيق ذكاء اصطناعي

يتحدث `maktaba-server mcp` [بروتوكول سياق النموذج](https://modelcontextprotocol.io) عبر الدخل والخرج
القياسيين. التطبيق هو من يشغّله، ولا يستمع شيء على الشبكة. مع Claude Code على جهاز Mac:

```sh
claude mcp add --scope user maktaba -- \
  /Applications/Maktaba.app/Contents/Resources/server/bin/maktaba-server mcp
```

ومع تطبيق له ملف JSON للخوادم:

```json
{"mcpServers": {"maktaba": {
  "command": "/Applications/Maktaba.app/Contents/Resources/server/bin/maktaba-server",
  "args": ["mcp"]}}}
```

| الأداة | ما تجيب به |
|---|---|
| `list_libraries` | المكتبات |
| `list_videos` | الفيديوهات، بالعنوان أو المكتبة أو اللغة |
| `get_video` | معلومات فيديو واحد وملفات ترجمته وفصوله |
| `get_subtitles` | ترجمات فيديو الموقوتة، أو جزء منها |
| `search_transcripts` | أين قيلت الكلمات، مع أوقاتها |

تأتي القوائم والترجمات في صفحات: أعد قيمة `next` في `cursor`. ومن جهاز آخر، شغّل الأمر عبر SSH:
`ssh <server> <path of maktaba-server> mcp`.

ما يقرؤه تطبيق الذكاء الاصطناعي يصل إلى نموذجه، وقد يكون في السحابة. وكل المكتبات مقروءة، أيًّا كان ما
يُسمح للحساب برؤيته في التطبيقات: فلا يستطيع تشغيل الأمر إلا من يشغّل الخادم.
