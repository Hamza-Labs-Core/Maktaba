### أُضيف

- **دفاتر تدريب Colab للتعلم الآلي (`tools/ml/`).** إضافة دفاتر تدريب Google Colab قابلة
  للاستئناف لنموذج `whisper-large-v3-turbo` (تدريب LoRA/كامل بأوزان FP32 ودقة مختلطة،
  تصفية المقاطع ≤ 30 ثانية و≤ 448 رمزاً، وتصدير CTranslate2 وMLX بأسماء وتخطيطات
  mlx-whisper) ونموذج `intfloat/multilingual-e5-small` (أمثلة سلبية ثابتة العرض بدون قيم
  فارغة مع `BatchSamplers.NO_DUPLICATES` وتصدير safetensors ببُعد 384)، مع أداة تحقق
  قائمة على AST تعمل ضمن اختبارات الوحدة في CI.
