# API models are (de)serialized by kotlinx.serialization; keep them and their
# generated serializers so field names on the wire never get renamed.
-keep class com.secondbrain.android.data.** { *; }
-keepclassmembers class **$$serializer { *; }
-keepattributes *Annotation*, InnerClasses, Signature
# OkHttp ships its own consumer rules; silence optional-platform warnings.
-dontwarn org.conscrypt.**
-dontwarn org.bouncycastle.**
-dontwarn org.openjsse.**
# Tink (EncryptedSharedPreferences) references compile-time-only annotations.
-dontwarn com.google.errorprone.annotations.**
