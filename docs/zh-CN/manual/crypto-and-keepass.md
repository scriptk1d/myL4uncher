# 83+ 算子密码学工作台、JSON/Diff 工作室与 KeePass KDBX 密码库

> **语言**: [English](../../en/manual/crypto-and-keepass.md) | 简体中文 · [文档首页](../README.md)

## 密码学与编码工作台（`crypto.workbench`）

基于纯 Go `pkg/cryptolab` 引擎构建，多步配方流水线在后台协程异步执行并支持代际取消（零 UI 卡顿）：
- **83+ 内置算子分类**：
  - **对称加密**：AES-GCM、AES-CBC、AES-CTR、ChaCha20-Poly1305、XChaCha20-Poly1305、3DES。
  - **非对称加密与签名证书**：RSA-OAEP/PSS/PKCS1v15、ECDSA（P-256/P-384/P-521）、Ed25519 密钥生成/签名/验签、X25519 密钥交换、PEM/DER 与 X.509 证书指纹解析、SSH 公钥指纹解析、JWT 解码/签发/验签。
  - **哈希、MAC 与密钥派生（KDF）**：MD5、SHA-1、SHA-224/256/384/512、SHA3-256/512、BLAKE2b/2s、CRC32/64、Adler32、HMAC、HKDF、PBKDF2、Argon2id/Argon2i、Scrypt、Bcrypt。
  - **编码、压缩与生成器**：Base64/Base64URL、Base32、Base58、Hex/Hexdump、URL 编解码、HTML 实体、Unicode 转义、Punycode、Gzip/Zlib/Deflate/Zstd 压缩解压、CSPRNG 安全随机 UUIDv4/v7、NanoID、密码生成器、信息熵分析、CIDR 子网计算及自定义配方保存。
- **JSON 格式化与路径查询（`crypto.json`）**：语法高亮美化、压缩、键排序、JSONPath 表达式提取以及一键生成 Go `struct` 类型定义。
- **文本与代码 Diff 对比（`crypto.diff`）**：基于 `mygo/ui/editor.DiffView` 支持双栏与合并视图切换、忽略空白差异及双文件载荷自动加载对比。

## KeePass `.kdbx` 密码库管理器（`keepass.vault`）

基于纯 Go `pkg/keepass` 与 `pkg/totp` 构建：
- **完整兼容 KDBX `3.1` / `4.0` / `4.1`**：支持主密码、XML v1/v2 密钥文件（含 32 字节 SHA-256 校验）、十六进制及原始二进制密钥文件；支持高迭代 Argon2id / Argon2d（含 SIMD 快速路径及与标准 `libargon2` 一致的非整除通道兼容）与 AES-KDF，以及 AES-256-CBC / ChaCha20 加密算法。
- **无损保存承诺**：新建、编辑分组与条目后保存时，严格保持原密码库的 KDBX 版本号、加密算法、KDF 内存/迭代/并发参数及扩展 `CustomData` 字段不被降级或丢失。
- **实时 RFC 6238 TOTP 动态口令**：自动解析条目中的 `otpauth://totp/...` 配置（支持 `SHA1`/`SHA256`/`SHA512`、6–8 位及自定义周期），每秒实时刷新验证码并支持一键复制。
