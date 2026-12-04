### أُضيف

- **استيراد النماذج المخصصة وربط تفعيلها بخط المعالجة وبوابة مقارنة A/B وواجهة `/api/ml/*`.**
  أُضيف الأمران `maktaba-pipeline ml import-model` (التحقق من ملفات safetensors فقط وفرض بُعد
  التمثيل 384 والاستبدال الذرّي ومنع استبدال نموذج نشط) و`maktaba-pipeline ml compare`، ورُبطت
  إعدادات `rules.transcription.custom_model` و`rules.search.custom_embed_model` عبر خط المعالجة
  ببصمات محمولة للنموذج وتصفية المتجهات بحسب النموذج، مع تحقق على القرص وبوابة عدم التراجع قبل
  تفعيل أي نموذج عبر `/api/ml/models`.
