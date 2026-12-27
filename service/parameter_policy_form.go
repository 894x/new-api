package service

import (
	"io"
	"maps"
	"mime"
	"mime/multipart"
	"net/url"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// Form observations expose file presence, never file bytes. Only replace
// scalar fields; a file cannot be deleted, copied or synthesized from a marker.
func RewritePolicyForm(original common.BodyStorage, contentType string, fields, data []byte) (common.BodyStorage, string, error) {
	limit := constant.MaxRequestBodyMB
	if limit <= 0 {
		limit = 128
	}
	maxBytes := int64(limit) << 20
	before := gjson.ParseBytes(fields).Map()
	after := gjson.ParseBytes(data).Map()
	changes := make(url.Values)
	for key, value := range after {
		if old, ok := before[key]; ok && old.Raw == value.Raw {
			continue
		}
		if key == "" || strings.ContainsAny(key, "\r\n\x00") {
			return nil, "", ErrParameterPolicyConfiguration
		}
		for _, scalar := range value.Array() {
			if scalar.IsObject() || scalar.IsArray() || scalar.Type == gjson.Null || scalar.String() == "[file]" {
				return nil, "", ErrParameterPolicyConfiguration
			}
			changes.Add(key, scalar.String())
		}
		if len(changes[key]) == 0 {
			return nil, "", ErrParameterPolicyConfiguration
		}
	}
	for key := range before {
		if _, ok := after[key]; !ok {
			changes[key] = nil
		}
	}
	if strings.HasPrefix(contentType, gin.MIMEPOSTForm) {
		raw, err := original.Bytes()
		if err != nil {
			return nil, "", err
		}
		values, err := url.ParseQuery(string(raw))
		if err != nil {
			return nil, "", err
		}
		maps.Copy(values, changes)
		encoded := values.Encode()
		if int64(len(encoded)) > maxBytes {
			return nil, "", common.ErrRequestBodyTooLarge
		}
		storage, err := common.CreateBodyStorage([]byte(encoded))
		return storage, contentType, err
	}
	_, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		return nil, "", err
	}
	src, err := original.NewReader()
	if err != nil {
		return nil, "", err
	}
	defer src.Close()
	in := multipart.NewReader(src, params["boundary"])
	pipe, output := io.Pipe()
	writer := multipart.NewWriter(output)
	contentType = writer.FormDataContentType()
	done := make(chan struct{})
	go func() {
		defer close(done)
		err := rewriteMultipartFields(in, writer, changes)
		_ = output.CloseWithError(err)
	}()
	body, err := common.CreateBodyStorageFromReader(pipe, original.Size(), maxBytes)
	_ = pipe.Close()
	<-done
	return body, contentType, err
}

func rewriteMultipartFields(in *multipart.Reader, out *multipart.Writer, changes url.Values) error {
	for {
		part, err := in.NextRawPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if _, changed := changes[part.FormName()]; changed {
			if part.FileName() != "" {
				return ErrParameterPolicyConfiguration
			}
			continue
		}
		dst, err := out.CreatePart(part.Header)
		if err != nil {
			return err
		}
		if _, err = io.Copy(dst, part); err != nil {
			return err
		}
	}
	for _, key := range slices.Sorted(maps.Keys(changes)) {
		for _, value := range changes[key] {
			if err := out.WriteField(key, value); err != nil {
				return err
			}
		}
	}
	return out.Close()
}

func FormPolicyFields(storage common.BodyStorage, contentType string) ([]byte, error) {
	if strings.HasPrefix(contentType, gin.MIMEMultipartPOSTForm) {
		r, err := storage.NewReader()
		if err != nil {
			return nil, err
		}
		defer r.Close()
		return relaycommon.MultipartCapabilityParameters(r, contentType)
	}
	raw, err := storage.Bytes()
	if err != nil {
		return nil, err
	}
	fields, err := url.ParseQuery(string(raw))
	if err != nil {
		return nil, err
	}
	return relaycommon.FormCapabilityParameters(fields)
}
