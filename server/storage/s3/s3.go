package s3

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"bokforing/storage"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

type S3StorageClient struct {
	client        *s3.Client
	presignClient *s3.PresignClient
}

const (
	EnvS3Bucket   = "S3_BUCKET"
	EnvS3Region   = "S3_REGION"
	EnvS3Endpoint = "S3_ENDPOINT"

	// MaxReadObjectSizeBytes limits the maximum object payload read into memory to prevent OOM (100 MB).
	MaxReadObjectSizeBytes int64 = 100 << 20
)

var ErrObjectTooLarge = errors.New("storage: object exceeds maximum permitted read size (100 MB)")

func Init(region string, endpoint string) error {
	storage.SetStorageConstructor(func() (storage.StorageClient, error) {
		return NewS3StorageClient(context.Background(), region, endpoint)
	})
	return nil
}

func NewS3StorageClient(ctx context.Context, region string, endpoint string) (storage.StorageClient, error) {
	var cfg aws.Config
	var err error

	var opts []func(*config.LoadOptions) error
	opts = append(opts, config.WithRegion(region))
	if endpoint != "" {
		opts = append(opts, config.WithBaseEndpoint(endpoint))
	}

	cfg, err = config.LoadDefaultConfig(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("unable to load SDK config: %w", err)
	}

	client := s3.NewFromConfig(cfg)
	presignClient := s3.NewPresignClient(client)

	return &S3StorageClient{
		client:        client,
		presignClient: presignClient,
	}, nil
}

func (s *S3StorageClient) GetCurrentRevision(ctx context.Context, bucket string, object string) (string, error) {
	out, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(object),
	})
	if err != nil {
		var notFound *types.NotFound
		if errors.As(err, &notFound) {
			return "", nil // or handle Not Found explicitly depending on usage
		}
		// Some S3 compatibles return 404 differently, try to guess
		return "", err
	}
	if out.ETag == nil {
		return "", nil
	}
	return *out.ETag, nil
}

func preparePutObjectInput(bucket string, file string, data []byte) (*s3.PutObjectInput, error) {
	contentType := storage.ContentTypeFromKey(file)
	var contentEncoding *string
	payload := data

	if storage.IsBrotliKey(file) {
		compressed, err := storage.CompressBrotli(data)
		if err != nil {
			return nil, fmt.Errorf("failed to compress brotli payload for %s: %w", file, err)
		}
		payload = compressed
		contentEncoding = aws.String("br")
	}

	input := &s3.PutObjectInput{
		Bucket:            aws.String(bucket),
		Key:               aws.String(file),
		Body:              bytes.NewReader(payload),
		ContentType:       aws.String(contentType),
		ContentEncoding:   contentEncoding,
		ChecksumAlgorithm: types.ChecksumAlgorithmSha256,
	}
	return input, nil
}

func (s *S3StorageClient) WriteObject(ctx context.Context, bucket string, file string, data []byte) (string, error) {
	putInput, err := preparePutObjectInput(bucket, file, data)
	if err != nil {
		return "", err
	}

	out, err := s.client.PutObject(ctx, putInput)
	if err != nil {
		return "", err
	}
	if out.ETag == nil {
		return "", nil
	}
	return *out.ETag, nil
}

func (s *S3StorageClient) WriteRawObject(ctx context.Context, bucket string, file string, data []byte) (string, error) {
	contentType := storage.ContentTypeFromKey(file)
	var contentEncoding *string
	if storage.IsBrotliKey(file) {
		contentEncoding = aws.String("br")
	}
	out, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:            aws.String(bucket),
		Key:               aws.String(file),
		Body:              bytes.NewReader(data),
		ContentType:       aws.String(contentType),
		ContentEncoding:   contentEncoding,
		ChecksumAlgorithm: types.ChecksumAlgorithmSha256,
	})
	if err != nil {
		return "", err
	}
	if out.ETag == nil {
		return "", nil
	}
	return *out.ETag, nil
}

func (s *S3StorageClient) WriteObjectIfRevisionMatch(ctx context.Context, bucket string, file string, data []byte, revision string) (string, error) {
	putInput, err := preparePutObjectInput(bucket, file, data)
	if err != nil {
		return "", err
	}

	if revision == "" {
		// Does not exist case
		putInput.IfNoneMatch = aws.String("*")
		out, err := s.client.PutObject(ctx, putInput)
		if err != nil {
			// S3 (and Scaleway) returns an error if object already exists when If-None-Match: * is used
			return "", err
		}
		if out.ETag == nil {
			return "", nil
		}
		return *out.ETag, nil
	}

	// We need to match the existing revision (ETag).
	// AWS S3 and modern S3-compatible providers support conditional writes via If-Match on PutObject.
	// We also perform a HeadObject pre-check to fail early before uploading payloads, and set IfMatch
	// on the PutObject request to eliminate TOCTOU race conditions where supported by the storage engine.
	head, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(file),
	})
	if err != nil {
		return "", err
	}
	if head.ETag == nil || *head.ETag != revision {
		return "", storage.RevisionWriteError
	}

	putInput.IfMatch = aws.String(revision)
	out, err := s.client.PutObject(ctx, putInput)
	if err != nil {
		return "", err
	}
	if out.ETag == nil {
		return "", nil
	}
	return *out.ETag, nil
}

func (s *S3StorageClient) ReadRawObject(ctx context.Context, bucket string, file string) ([]byte, string, error) {
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(file),
	})
	if err != nil {
		return nil, "", err
	}
	defer out.Body.Close()

	// Guard against unbounded read to prevent memory exhaustion (limit to MaxReadObjectSizeBytes + 1)
	data, err := io.ReadAll(io.LimitReader(out.Body, MaxReadObjectSizeBytes+1))
	if err != nil {
		return nil, "", err
	}
	if int64(len(data)) > MaxReadObjectSizeBytes {
		return nil, "", ErrObjectTooLarge
	}

	etag := ""
	if out.ETag != nil {
		etag = *out.ETag
	}

	return data, etag, nil
}

func (s *S3StorageClient) ReadObject(ctx context.Context, bucket string, file string) ([]byte, string, error) {
	data, etag, err := s.ReadRawObject(ctx, bucket, file)
	if err != nil {
		return nil, "", err
	}

	if storage.IsBrotliKey(file) {
		decompressed, err := storage.DecompressBrotli(data)
		if err != nil {
			return nil, "", fmt.Errorf("failed to decompress brotli payload for %s: %w", file, err)
		}
		data = decompressed
	}

	return data, etag, nil
}

func (s *S3StorageClient) GetObjectLink(ctx context.Context, bucket string, object string, duration int, IPAddress string) (string, error) {
	input := &s3.GetObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(object),
	}
	if storage.IsBrotliKey(object) {
		input.ResponseContentEncoding = aws.String("br")
		input.ResponseContentType = aws.String(storage.ContentTypeFromKey(object))
	}

	req, err := s.presignClient.PresignGetObject(ctx, input, s3.WithPresignExpires(time.Duration(duration)*time.Second))

	if err != nil {
		return "", err
	}

	return req.URL, nil
}

func (s *S3StorageClient) GetUploadLink(ctx context.Context, bucket string, object string, duration int, contentType string) (string, error) {
	input := &s3.PutObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(object),
	}
	if contentType != "" {
		input.ContentType = aws.String(contentType)
	}

	req, err := s.presignClient.PresignPutObject(ctx, input, s3.WithPresignExpires(time.Duration(duration)*time.Second))
	if err != nil {
		return "", err
	}

	return req.URL, nil
}

func (s *S3StorageClient) DeleteObject(ctx context.Context, bucket string, object string) error {
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(object),
	})
	return err
}

func (s *S3StorageClient) ListPrefixes(ctx context.Context, bucket string, prefix string, delimiter string) ([]string, error) {
	var prefixes []string

	paginator := s3.NewListObjectsV2Paginator(s.client, &s3.ListObjectsV2Input{
		Bucket:    aws.String(bucket),
		Prefix:    aws.String(prefix),
		Delimiter: aws.String(delimiter),
	})

	for paginator.HasMorePages() {
		page, err := paginator.NextPage(ctx)
		if err != nil {
			return nil, err
		}

		for _, commonPrefix := range page.CommonPrefixes {
			if commonPrefix.Prefix != nil {
				prefixes = append(prefixes, *commonPrefix.Prefix)
			}
		}
	}

	return prefixes, nil
}

func (s *S3StorageClient) ListObjects(ctx context.Context, bucket string, prefix string) ([]storage.StorageObject, error) {
	var objects []storage.StorageObject

	paginator := s3.NewListObjectsV2Paginator(s.client, &s3.ListObjectsV2Input{
		Bucket: aws.String(bucket),
		Prefix: aws.String(prefix),
	})

	for paginator.HasMorePages() {
		page, err := paginator.NextPage(ctx)
		if err != nil {
			return nil, err
		}

		for _, item := range page.Contents {
			if item.Key != nil {
				var lastMod time.Time
				if item.LastModified != nil {
					lastMod = *item.LastModified
				}
				objects = append(objects, storage.StorageObject{
					Key:          *item.Key,
					LastModified: lastMod,
				})
			}
		}
	}

	return objects, nil
}
