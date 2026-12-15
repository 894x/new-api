package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/QuantumNous/new-api/setting/system_setting"
	cos "github.com/tencentyun/cos-go-sdk-v5"
)

type relayMediaUpload struct {
	Bucket, Region, ObjectKey string
	ContentType, SHA256       string
	FileSize                  int64
}

type cosMediaStore struct {
	config    system_setting.AssetStorageConfig
	transport http.RoundTripper
}

func (s *cosMediaStore) client(object *relayMediaUpload) *cos.Client {
	location := s.config
	location.Bucket, location.Region = object.Bucket, object.Region
	return cos.NewClient(&cos.BaseURL{BucketURL: location.Endpoint()}, &http.Client{
		Timeout:       10 * time.Minute,
		Transport:     &cos.AuthorizationTransport{SecretID: s.config.SecretID, SecretKey: s.config.SecretKey, SessionToken: s.config.SessionToken, Transport: s.transport},
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
	})
}

func (s *cosMediaStore) Put(ctx context.Context, object *relayMediaUpload, body io.Reader) error {
	client := s.client(object)
	// A retry may follow a successful PUT whose response or DB commit was lost.
	response, err := client.Object.Head(ctx, object.ObjectKey, nil)
	if err == nil {
		response.Body.Close()
		if response.ContentLength != object.FileSize || response.Header.Get("x-cos-meta-sha256") != object.SHA256 {
			return errors.New("stored object content does not match import")
		}
		return nil
	}
	if response != nil {
		response.Body.Close()
		if response.StatusCode != http.StatusNotFound {
			return errors.New("COS object verification failed")
		}
	} else {
		return errors.New("COS object verification failed")
	}
	headers := &http.Header{}
	headers.Set("x-cos-meta-sha256", object.SHA256)
	response, err = client.Object.Put(ctx, object.ObjectKey, body, &cos.ObjectPutOptions{ObjectPutHeaderOptions: &cos.ObjectPutHeaderOptions{ContentType: object.ContentType, ContentLength: object.FileSize, XCosMetaXXX: headers}})
	if response != nil {
		response.Body.Close()
	}
	if err != nil {
		return errors.New("COS upload failed")
	}
	response, err = client.Object.Head(ctx, object.ObjectKey, nil)
	if response != nil {
		defer response.Body.Close()
	}
	if err != nil || response.ContentLength != object.FileSize || response.Header.Get("x-cos-meta-sha256") != object.SHA256 {
		return errors.New("COS uploaded object verification failed")
	}
	return nil
}

func (s *cosMediaStore) Sign(ctx context.Context, object *relayMediaUpload) (string, error) {
	query := &url.Values{}
	if s.config.SessionToken != "" {
		query.Set("x-cos-security-token", s.config.SessionToken)
	}
	result, err := s.client(object).Object.GetPresignedURL(ctx, http.MethodGet, object.ObjectKey, s.config.SecretID, s.config.SecretKey, s.config.URLLifetime, &cos.PresignedURLOptions{Query: query})
	if err != nil {
		return "", errors.New("COS download authorization failed")
	}
	return result.String(), nil
}

func (s *cosMediaStore) Delete(ctx context.Context, object *relayMediaUpload) error {
	response, err := s.client(object).Object.Delete(ctx, object.ObjectKey)
	if response != nil {
		response.Body.Close()
	}
	if err != nil && (response == nil || response.StatusCode != http.StatusNotFound) {
		return errors.New("COS object deletion failed")
	}
	return nil
}
