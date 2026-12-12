# NCM 转 MP3

一款用 **Go + MyGo** 写的 macOS 原生桌面应用：把网易云音乐下载的 `.ncm` 文件还原成普通 MP3 / FLAC。

界面由 MyGo 自己用 Metal 绘制，没有网页、没有 JavaScript，也不启动 WebView；解密和转码全部在本机完成，不联网、不上传文件。

![NCM 转 MP3](docs/screenshot.png)

## 功能

- **原生 macOS 界面**：Go + MyGo 的 native UI，支持浅色/深色外观。
- **批量拖放**：把 `.ncm` 文件或整个文件夹拖进窗口；也可以从 Finder 直接双击 `.ncm` 打开。
- **无损还原**：默认 `自动` 模式不重新编码，MP3 仍是 MP3，FLAC 仍是无损 FLAC。
- **转成 MP3**：选择 `MP3` 后，FLAC / M4A / OGG / WAV 源会调用 ffmpeg 转成 320k MP3（可改比特率）。
- **写入标签与封面**：MP3 写 ID3v2.3，FLAC 写 Vorbis Comment + PICTURE；标题、歌手、专辑、封面都会带上，也可以额外把封面导出为图片。
- **自动匹配网易云 meta 封面**：下载目录里的 `meta/track-<musicId>.jpg` 会被自动找到并优先嵌入（通常为 1280×1280 高清图），找不到时才用 NCM 内嵌封面。
- **不会误覆盖**：默认遇到同名文件自动重命名，也可以选择跳过或覆盖。
- **本地校验**：转换后用元数据里的 `mp3DocId` 对比解密音频 MD5，确认逐字节还原。
- **Finder 集成**：完成的文件可以一键在 Finder 中显示。

## 直接运行

构建好的应用在：

```text
build/darwin-universal/NCM 转 MP3.app
build/darwin-universal/ncm-to-mp3-1.0.0.dmg
```

`darwin-universal` 同时包含 Apple Silicon 与 Intel 代码。

把 `.app` 拖进「应用程序」即可。当前构建是 ad-hoc 签名；如果 macOS 首次打开时提示“无法验证开发者”，右键应用 →「打开」，或在「系统设置 → 隐私与安全性」里允许一次。

需要 **macOS 13 或更高版本**。

### 使用

1. 把 `.ncm` 文件（或包含 `.ncm` 的文件夹）拖进窗口，或点「添加文件」。
2. 在右侧选择输出格式：
   - `自动`：保留原始格式，最推荐，无损；
   - `MP3`：统一转 MP3，FLAC 源会调用 ffmpeg；
   - `FLAC`：只对 FLAC 源有效。
3. 按需修改比特率、输出目录、标签/封面开关、同名文件策略。
4. 点「开始转换」。完成后点行尾的 ↗ 图标可在 Finder 中定位文件。

默认输出到每个源文件所在目录；指定输出目录后，所有结果都放到那里。

## 从源码构建

需要 **Go 1.27+**。MyGo 的 CLI 已经作为 Go tool 固定在 `go.mod` 里，不需要全局安装：

```bash
cd ncm2mp3-app

# 开发模式：修改 Go 文件后自动重新编译并重启
go tool mygo dev

# 构建 .app 和 .dmg
go tool mygo build

# 运行测试
go test ./...
```

构建产物在 `build/<os>-<arch>/`。如果要构建 Intel + Apple Silicon 通用包：

```bash
go tool mygo build -platform darwin/universal
```

> 当前工程锁定 MyGo `v1.0.0-beta.11`。`go tool mygo` 会使用 `go.mod` 中的 tool 版本。

## 实现结构

```text
ncm2mp3-app/
├── main.go                 应用状态、文件操作、转换队列、菜单
├── view.go                 MyGo native UI（视图、样式、行、侧栏）
├── internal/ncm/
│   ├── crypto.go           AES-128-ECB、PKCS#7、NCM 流密码
│   ├── container.go        NCM 头、密钥、元数据、封面、格式嗅探
│   ├── audio.go            解密音频流读取器
│   ├── id3.go              ID3v2.3 写入
│   ├── flac.go             FLAC Vorbis Comment / PICTURE 写入
│   ├── convert.go          命名、输出、ffmpeg、MD5 校验
│   └── ncm_test.go         合成容器与核心逻辑测试
├── main_test.go            无窗口的 UI 测试
├── mygo.json               应用名、Bundle ID、文件关联
└── resources/icon.png      1024×1024 应用图标
```

### NCM 解密

1. `key_blob` 逐字节 XOR `0x64`，AES-128-ECB 解密（密钥 `hzHRAmso5kInbaxW`），去掉 PKCS#7 填充和 `neteasecloudmusic` 前缀，得到音频密钥；同时兼容没有 AES 层的早期格式。
2. `meta_blob` XOR `0x63`，去掉 `163 key(Don't modify):`，Base64 解码后用 `#14ljk_!\]&0U<'(` 做 AES-128-ECB 解密，得到 `music:` 开头的 JSON。
3. 封面区包含 CRC、版本、帧长度、图片长度；按帧长度跳过填充，避免把封面填充当成音频。
4. 音频用 NCM 自定义的 RC4 风格密钥流解密，密钥流周期 256 字节，按音频区内偏移计算。
5. 网易云下载目录里的 `meta/track-<musicId>.jpg` 会按 NCM 元数据中的 `musicId` 自动匹配（同一目录、父目录以及最多 4 层上级目录下的 `meta`）；找到后优先作为封面，否则回退到 NCM 内嵌封面。
6. MP3 输出会剥掉源文件开头的旧 ID3v2 标签再写入新标签；FLAC 输出只重写元数据块，音频帧原样复制。

## 测试与验证

```bash
go test ./...        # 核心 + UI 视图测试
go vet ./...
```

测试覆盖：AES FIPS-197 向量、流密码与朴素实现逐字节对比、分块偏移、封面填充/无填充/旧版布局、旧版密钥、损坏元数据、ID3 标签、FLAC 标签合并、封面导出、meta 封面匹配与优先级、MP3 标签替换、MD5 校验、无 tag 时逐字节一致、FLAC→MP3 转码（需本机有 ffmpeg）、UI 空状态与非法文件拖放。

另外用公开 NCM 样本验证过：解析出的标题/歌手/专辑/封面正确，解密音频的 MD5 与容器里的 `mp3DocId` 完全一致，还原的 FLAC 可被 ffmpeg 正常解码。

在真实网易云下载目录（42 个 NCM + 43 张 `meta/track-*.jpg`）中验证：42/42 通过 `musicId` 命中 meta 封面；对没有内嵌封面的 NCM 转换后，MP3 的 APIC 图片与 `meta/track-<musicId>.jpg` 逐字节一致。项目内不附带任何版权音频或封面。

## 已知限制

- 只支持经典 NCM 容器（文件头 `CTENFDAM`）；不支持 `.qmc`、`.mflac`、`.mgg` 等其它格式。
- FLAC→MP3 需要本机安装 `ffmpeg`（应用会自动查找 `PATH`、`/opt/homebrew/bin`、`/usr/local/bin`）。没有 ffmpeg 时仍可用「自动」无损导出 FLAC。
- 应用不联网，不做账号验证，也不提供下载功能。
- 已提供 `darwin-universal` 构建，同时支持 Apple Silicon 与 Intel。
- ad-hoc 签名版本只适合本机/自用分发，公开分发建议使用 Developer ID 签名与公证。

## 免责声明

本项目仅用于学习文件格式，以及转换**你合法拥有**的音乐文件。请遵守网易云音乐服务条款与当地版权法律，不要传播解密后的受版权保护内容。

## License

MIT
