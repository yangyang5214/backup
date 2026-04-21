package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"gopkg.in/yaml.v3"
)

type s3Section struct {
	Endpoint           string `yaml:"endpoint"`
	Region             string `yaml:"region"`
	Bucket             string `yaml:"bucket"`
	AccessKeyID        string `yaml:"access_key_id"`
	SecretAccessKey    string `yaml:"secret_access_key"`
	AccessKeyIDEnv     string `yaml:"access_key_id_env"`
	SecretAccessKeyEnv string `yaml:"secret_access_key_env"`
	UsePathStyle       bool   `yaml:"use_path_style"`
}

// S3ConfigFile 对应 ~/.backup/s3.yaml。
type S3ConfigFile struct {
	S3     s3Section `yaml:"s3"`
	Prefix string    `yaml:"prefix"`
}

type uploadJob struct {
	localPath string
	objectKey string
}

func loadS3Config(path string) (S3ConfigFile, error) {
	var cfg S3ConfigFile
	b, err := os.ReadFile(path)
	if err != nil {
		return cfg, err
	}
	if err := yaml.Unmarshal(b, &cfg); err != nil {
		return cfg, err
	}
	expandEnvInPlace(&cfg.S3.Endpoint)
	expandEnvInPlace(&cfg.S3.Region)
	expandEnvInPlace(&cfg.S3.Bucket)
	expandEnvInPlace(&cfg.S3.AccessKeyID)
	expandEnvInPlace(&cfg.S3.SecretAccessKey)
	expandEnvInPlace(&cfg.Prefix)
	return cfg, nil
}

// loadFilesList 读取纯文本清单：一行一个路径；空行跳过；trim 后以 # 开头的行为注释。
func loadFilesList(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out = append(out, line)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func expandEnvInPlace(s *string) {
	if s == nil || *s == "" {
		return
	}
	*s = os.ExpandEnv(*s)
}

func resolveS3Credentials(s3s *s3Section) (ak, sk string, err error) {
	ak = strings.TrimSpace(s3s.AccessKeyID)
	sk = strings.TrimSpace(s3s.SecretAccessKey)

	akEnv := s3s.AccessKeyIDEnv
	if akEnv == "" {
		akEnv = "AWS_ACCESS_KEY_ID"
	}
	skEnv := s3s.SecretAccessKeyEnv
	if skEnv == "" {
		skEnv = "AWS_SECRET_ACCESS_KEY"
	}

	if ak == "" {
		ak = strings.TrimSpace(os.Getenv(akEnv))
	}
	if sk == "" {
		sk = strings.TrimSpace(os.Getenv(skEnv))
	}
	if ak == "" || sk == "" {
		return "", "", fmt.Errorf("请在 s3.yaml 填写 access_key_id / secret_access_key，或设置环境变量 %s / %s", akEnv, skEnv)
	}
	return ak, sk, nil
}

func normalizeEndpoint(endpoint string) string {
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" {
		return endpoint
	}
	if !strings.HasPrefix(endpoint, "http://") && !strings.HasPrefix(endpoint, "https://") {
		endpoint = "https://" + endpoint
	}
	return strings.TrimRight(endpoint, "/")
}

func newS3Client(ctx context.Context, endpoint, region, ak, sk string, usePathStyle bool) (*s3.Client, error) {
	cfg, err := awsconfig.LoadDefaultConfig(ctx,
		awsconfig.WithRegion(region),
		awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(ak, sk, "")),
	)
	if err != nil {
		return nil, err
	}
	return s3.NewFromConfig(cfg, func(o *s3.Options) {
		o.BaseEndpoint = aws.String(endpoint)
		o.UsePathStyle = usePathStyle
	}), nil
}

func resolveLocalPath(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", errors.New("空路径")
	}
	p = os.ExpandEnv(p)

	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	switch {
	case p == "~":
		p = home
	case strings.HasPrefix(p, "~/"):
		p = filepath.Join(home, strings.TrimPrefix(p, "~/"))
	}

	p = filepath.Clean(p)
	return filepath.Abs(p)
}

func buildUploadJobs(prefix string, entries []string) ([]uploadJob, error) {
	prefix = strings.Trim(strings.TrimSpace(prefix), "/")
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("主目录: %w", err)
	}
	homeClean := filepath.Clean(home)

	var jobs []uploadJob
	seen := map[string]struct{}{}

	for _, raw := range entries {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		abs, err := resolveLocalPath(raw)
		if err != nil {
			return nil, fmt.Errorf("%q: %w", raw, err)
		}

		st, err := os.Stat(abs)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", abs, err)
		}

		if !st.IsDir() {
			key, err := objectKeyForUpload(homeClean, prefix, abs, abs)
			if err != nil {
				return nil, err
			}
			if _, ok := seen[key]; ok {
				return nil, fmt.Errorf("对象键重复: %s", key)
			}
			seen[key] = struct{}{}
			jobs = append(jobs, uploadJob{localPath: abs, objectKey: key})
			continue
		}

		err = filepath.WalkDir(abs, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				return nil
			}
			key, err := objectKeyForUpload(homeClean, prefix, abs, path)
			if err != nil {
				return err
			}
			if _, ok := seen[key]; ok {
				return fmt.Errorf("对象键重复: %s", key)
			}
			seen[key] = struct{}{}
			jobs = append(jobs, uploadJob{localPath: path, objectKey: key})
			return nil
		})
		if err != nil {
			return nil, err
		}
	}

	if len(jobs) == 0 {
		return nil, errors.New("没有可上传的文件（请检查 files 是否为空目录）")
	}
	return jobs, nil
}

// objectKeyForUpload：若 filePath 位于用户主目录下，对象键为相对主目录的路径（POSIX），例如 ~/.ssh/config -> .ssh/config；
// 否则仍按相对本次扫描根目录 rootDir 计算（与旧行为一致）。
func objectKeyForUpload(homeClean, prefix, rootDir, filePath string) (string, error) {
	fileClean := filepath.Clean(filePath)
	if pathWithinHome(fileClean, homeClean) {
		rel, err := filepath.Rel(homeClean, fileClean)
		if err != nil {
			return "", err
		}
		if rel == "." {
			rel = filepath.Base(fileClean)
		}
		key := filepath.ToSlash(rel)
		key = strings.TrimLeft(key, "/")
		if prefix != "" {
			key = prefix + "/" + key
		}
		return key, nil
	}
	return objectKeyForFile(prefix, rootDir, filePath)
}

func pathWithinHome(path, home string) bool {
	if path == home {
		return true
	}
	sep := string(os.PathSeparator)
	return strings.HasPrefix(path, home+sep)
}

func objectKeyForFile(prefix, rootDir, filePath string) (string, error) {
	rel, err := filepath.Rel(rootDir, filePath)
	if err != nil {
		return "", err
	}
	if rel == "." {
		rel = filepath.Base(filePath)
	}
	key := filepath.ToSlash(rel)
	key = strings.TrimLeft(key, "/")
	if prefix != "" {
		key = prefix + "/" + key
	}
	return key, nil
}

func mustHome() string {
	h, err := os.UserHomeDir()
	if err != nil {
		log.Fatalf("无法解析用户主目录: %v", err)
	}
	return h
}
