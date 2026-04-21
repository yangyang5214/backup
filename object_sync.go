package main

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"io"
	"os"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// classifyUpload 与 uploadObjectIfChanged 的跳过判定一致，供 dry-run 列出 SKIP / 将上传。
func classifyUpload(bucket, key, localPath string, force bool, idx *MD5Index) (skip bool, err error) {
	st, err := os.Stat(localPath)
	if err != nil {
		return false, err
	}
	md5hex, err := fileMD5Hex(localPath)
	if err != nil {
		return false, err
	}
	if idx != nil && idx.shouldSkipByMD5Index(bucket, key, st, md5hex, force) {
		return true, nil
	}
	return false, nil
}

// uploadObjectIfChanged：根据 ~/.backup/object-md5.json 中的 md5+size 对照；一致则跳过。force 为 true 时始终上传。上传成功后更新索引并 save。
func uploadObjectIfChanged(ctx context.Context, client *s3.Client, bucket, key, localPath string, force bool, idx *MD5Index) (skipped bool, err error) {
	st, err := os.Stat(localPath)
	if err != nil {
		return false, err
	}

	md5hex, err := fileMD5Hex(localPath)
	if err != nil {
		return false, err
	}

	if !force && idx != nil && idx.shouldSkipByMD5Index(bucket, key, st, md5hex, false) {
		return true, nil
	}

	if err := putObjectSimple(ctx, client, bucket, key, localPath); err != nil {
		return false, err
	}

	idx.setEntry(bucket, key, md5hex, st.Size())
	if err := idx.save(); err != nil {
		return false, fmt.Errorf("已上传但保存本地 MD5 索引失败: %w", err)
	}
	return false, nil
}

func putObjectSimple(ctx context.Context, client *s3.Client, bucket, key, localPath string) error {
	f, err := os.Open(localPath)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
		Body:   f,
	})
	return err
}

func fileMD5Hex(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := md5.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
