# backup

将本地文件批量上传到 **S3 兼容对象存储**（如腾讯云 COS、MinIO 等）的小型 CLI。默认配置放在 `~/.backup/`，用本地 **MD5 + 文件大小** 索引跳过未变化的对象，减少重复上传。

## 构建

```bash
go build -o backup .
```

## 首次运行

使用默认配置路径时，若 `~/.backup` 或示例文件不存在，程序会创建目录并写入内置示例：

| 文件 | 作用 |
|------|------|
| `~/.backup/s3.yaml` | Endpoint、Region、Bucket、密钥、`prefix` 等 |
| `~/.backup/files.txt` | 待上传路径清单，一行一条 |

请编辑 `s3.yaml` 填入真实 Bucket 与凭证；密钥可留空并设置环境变量 `AWS_ACCESS_KEY_ID` / `AWS_SECRET_ACCESS_KEY`（或通过 YAML 中的 `access_key_id_env` / `secret_access_key_env` 指定变量名）。

## 路径清单 `files.txt`

- 每行一个路径；空行忽略；`#` 开头为注释。
- 支持 `~`、`$VAR`；相对路径相对于**运行 `backup` 时的当前工作目录**。
- 若为目录，会递归上传其中文件。
- 位于用户主目录下的文件，对象键默认为**相对 `$HOME` 的路径**（POSIX 斜杠），再拼接 YAML 里的 `prefix`（若有）。

## 跳过上传：`object-md5.json`

上传成功后，会在 **`~/.backup/object-md5.json`** 记录每个对象（键为 `bucket|objectKey`）的 **MD5（十六进制）** 与 **大小**。下次若本地文件 **大小与 MD5 均与索引一致**，则跳过上传。

- **`--force`**：忽略索引，始终上传并在成功后更新索引。
- **`--dry-run`**：不连对象存储、不上传；按当前索引打印每个文件是 **将上传** 还是 **SKIP md5 一致**。

## 命令行

```text
backup [flags]
```

| 标志 | 说明 |
|------|------|
| `-S`, `--s3-config` | S3 配置 YAML，默认 `~/.backup/s3.yaml` |
| `-F`, `--files-config` | 路径清单，默认 `~/.backup/files.txt` |
| `--dry-run` | 仅解析并按 MD5 对照列出将上传/跳过 |
| `--force` | 忽略本地 MD5 索引，强制上传 |

长选项须使用两个连字符（如 `--s3-config`），避免被错误解析。

## 依赖

- Go 1.25+（见 `go.mod`）
- AWS SDK for Go v2（S3 API）
