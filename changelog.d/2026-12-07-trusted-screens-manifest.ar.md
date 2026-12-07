### أُضيف

- **يجوز للإضافات المدمجة أن تعلن عن شاشات وإجراءات وبيانات.** صار جدول `[trusted]` في بيان
  الطرف الأول يقبل `screen` و`action` و`data` و`owns` و`host_ops` و`catchup`، وشاشاته مستندات
  screen@1 تُفحص مقابل [shared/plugins/screen.schema.json](shared/plugins/screen.schema.json).
  ويرفض كل مدقّق المعيب منها بخطأ `manifest_bad_screen` أو `manifest_bad_action` أو
  `manifest_bad_data`، ويرفض بيان الطرف الثالث الذي يستعمل هذه المفاتيح بخطأ
  `plugin_trusted_field`. انظر
  [docs/developers/plugins/first-party.ar.md](docs/developers/plugins/first-party.ar.md).
