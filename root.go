package main

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

var (
	s3ConfigPath    string
	filesConfigPath string
	dryRun          bool
	forceUpload     bool
)

var rootCmd = &cobra.Command{
	Use:   "backup",
	Short: "按配置文件将本地文件上传到 S3 兼容对象存储（如腾讯云 COS）",
	Long: `默认读取 ~/.backup/s3.yaml 与 ~/.backup/files.txt（即 $HOME/.backup）。
若使用上述默认路径且文件尚不存在，会自动创建 ~/.backup 并生成示例配置。
上传会与 ~/.backup/object-md5.json 中已记录的对象 MD5 与大小对照，一致则跳过；需全量覆盖请加 --force。
长选项须使用两个连字符（如 --s3-config）；也可用简写 -S / -F。`,
	SilenceUsage: true,
	RunE:         runUpload,
}

func init() {
	_, defS3, defFiles := defaultConfigPaths()

	rootCmd.Flags().StringVarP(&s3ConfigPath, "s3-config", "S", defS3, "S3 配置（YAML）")
	rootCmd.Flags().StringVarP(&filesConfigPath, "files-config", "F", defFiles, "路径清单（纯文本，一行一条）")
	rootCmd.Flags().BoolVar(&dryRun, "dry-run", false, "只解析配置并按本地 MD5 对照列出将上传或跳过的对象，不实际上传")
	rootCmd.Flags().BoolVar(&forceUpload, "force", false, "忽略 ~/.backup/object-md5.json 对照，始终上传并刷新索引")
}

func runUpload(_ *cobra.Command, _ []string) error {
	log.SetFlags(0)

	if err := bootstrapDefaultConfigs(s3ConfigPath, filesConfigPath); err != nil {
		return err
	}

	s3Cfg, err := loadS3Config(s3ConfigPath)
	if err != nil {
		return fmt.Errorf("加载 S3 配置失败: %w", err)
	}

	paths, err := loadFilesList(filesConfigPath)
	if err != nil {
		return fmt.Errorf("加载文件列表失败: %w", err)
	}

	endpoint := normalizeEndpoint(s3Cfg.S3.Endpoint)
	if endpoint == "" {
		return fmt.Errorf("配置 s3.endpoint 不能为空（COS 等请填写地域 Endpoint）")
	}
	if strings.TrimSpace(s3Cfg.S3.Region) == "" {
		return fmt.Errorf("配置 s3.region 不能为空")
	}
	if strings.TrimSpace(s3Cfg.S3.Bucket) == "" {
		return fmt.Errorf("配置 s3.bucket 不能为空")
	}
	if len(paths) == 0 {
		return fmt.Errorf("文件列表不能为空（请检查文件中是否有有效路径行）")
	}

	jobs, err := buildUploadJobs(s3Cfg.Prefix, paths)
	if err != nil {
		return fmt.Errorf("解析文件列表失败: %w", err)
	}

	bucket := strings.TrimSpace(s3Cfg.S3.Bucket)

	idx, err := loadMD5Index(objectMD5IndexPath())
	if err != nil {
		return fmt.Errorf("加载本地 MD5 索引失败: %w", err)
	}

	if dryRun {
		var wouldSkip, wouldUpload int
		for _, j := range jobs {
			skip, err := classifyUpload(bucket, j.objectKey, j.localPath, forceUpload, idx)
			if err != nil {
				return fmt.Errorf("%s: %w", j.localPath, err)
			}
			if skip {
				fmt.Printf("[dry-run] SKIP md5 一致 %s -> s3://%s/%s\n", j.localPath, bucket, j.objectKey)
				wouldSkip++
			} else {
				fmt.Printf("[dry-run] 将上传 %s -> s3://%s/%s\n", j.localPath, bucket, j.objectKey)
				wouldUpload++
			}
		}
		fmt.Printf("共 %d 个对象（将上传 %d，将跳过 %d）\n", len(jobs), wouldUpload, wouldSkip)
		return nil
	}

	ak, sk, err := resolveS3Credentials(&s3Cfg.S3)
	if err != nil {
		return err
	}

	ctx := context.Background()
	client, err := newS3Client(ctx, endpoint, strings.TrimSpace(s3Cfg.S3.Region), ak, sk, s3Cfg.S3.UsePathStyle)
	if err != nil {
		return fmt.Errorf("创建 S3 客户端失败: %w", err)
	}

	var fail, skipped, uploaded int
	for _, j := range jobs {
		start := time.Now()
		sk, err := uploadObjectIfChanged(ctx, client, bucket, j.objectKey, j.localPath, forceUpload, idx)
		if err != nil {
			log.Printf("上传失败 %s: %v", j.localPath, err)
			fail++
			continue
		}
		if sk {
			log.Printf("SKIP 未变化 %s -> %s (%s)", j.localPath, j.objectKey, time.Since(start).Truncate(time.Millisecond))
			skipped++
			continue
		}
		log.Printf("OK %s -> %s (%s)", j.localPath, j.objectKey, time.Since(start).Truncate(time.Millisecond))
		uploaded++
	}

	log.Printf("完成：新上传 %d，跳过 %d，失败 %d", uploaded, skipped, fail)
	if fail > 0 {
		return fmt.Errorf("%d 个对象上传失败", fail)
	}
	return nil
}
