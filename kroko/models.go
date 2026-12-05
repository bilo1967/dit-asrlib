package kroko

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

const defaultModel = "Kroko-IT-Community-64-L-Streaming-001.data"
const maxModelBytes = 512 << 20

// Model identifies a supported Kroko archive and its verification metadata.
type Model struct {
	ID       string `json:"id"`
	Language string `json:"language"`
	Label    string `json:"label"`
	Pro      bool   `json:"pro"`
	checksum string
}

var communityChecksums = map[string]string{
	"Kroko-DE-Community-128-L-Streaming-001.data": "8d39babf998aba69446b1c1e3ac780bf5f90887ad95b0d60eb4bd79d63998462",
	"Kroko-DE-Community-64-L-Streaming-001.data":  "0013d4b3e1216b4e0c15f18f345aa58ca8bb2cdbeff7a7d55a513f6b400862a5",
	"Kroko-EN-Community-128-L-Streaming-001.data": "095f7ea4bd879b4308b6b6a4db47e3993c38f863a593fa61fd5586798e514fc1",
	"Kroko-EN-Community-64-L-Streaming-001.data":  "59a1e64cfbe33d35096f69056c484f02778a5d2c0c95016d3e2948588fc72e9c",
	"Kroko-ES-Community-128-L-Streaming-001.data": "948747a3da9306f2b7e129620461adf41dccf0487575c8897f065d54d23ad015",
	"Kroko-ES-Community-64-L-Streaming-001.data":  "7b28a828ce99c8053fc6d1d44acb9ff7f2597ae878b565a2609337170ac1f240",
	"Kroko-FR-Community-128-L-Streaming-001.data": "40e7a7b949f4ea44d00ae6206023407eaaab9fd04835503ec6d54f99635ce82f",
	"Kroko-FR-Community-64-L-Streaming-001.data":  "1af97abc84f28c6765e50d62307d1ac477b50e7fc2e62d6704d6288e7c863d80",
	"Kroko-IT-Community-128-L-Streaming-001.data": "5ca623167ca622f2cf4b2f2eecf4442024f7a1ddf98555491424d51c9b5a18d5",
	"Kroko-IT-Community-64-L-Streaming-001.data":  "e74cd91f89970639476353cfb7ba5044da10e36d8fb99c3a7a41c8b7c253726d",
	"Kroko-PT-Community-128-L-Streaming-001.data": "ae56d9fb9ade6363f11848b5e17126fe272c10e2d0c8a894a2bca8c66c3448be",
	"Kroko-PT-Community-64-L-Streaming-001.data":  "36c4a92f25c9243cbd8f007cfc624b09986debf2919a1e397891e62e063d0e61",
	"Kroko-SV-Community-64-L-Streaming-001.data":  "e987a6909225c7fe939f75dcfbce8f387bd607b1da6849b5f4f6b2cde44afa6d",
}

var languages = []struct{ Code, Name string }{
	{"IT", "Italian"}, {"EN", "English"}, {"ES", "Spanish"}, {"DE", "German"},
	{"FR", "French"}, {"PT", "Portuguese"}, {"JP", "Japanese"}, {"BG", "Bulgarian"},
	{"PL", "Polish"}, {"SV", "Swedish"},
}

var catalog = func() []Model {
	proVersions := map[string][]int{
		"IT": {1}, "EN": {1, 2}, "ES": {1}, "DE": {1}, "FR": {2}, "PT": {1},
		"JP": {1, 2}, "BG": {1}, "PL": {1}, "SV": {1},
	}
	var models []Model
	for _, language := range languages {
		for _, chunks := range []int{64, 128} {
			id := fmt.Sprintf("Kroko-%s-Community-%d-L-Streaming-001.data", language.Code, chunks)
			if sum, ok := communityChecksums[id]; ok {
				models = append(models, Model{ID: id, Language: language.Name, Label: fmt.Sprintf("Community %d-L", chunks), checksum: sum})
			}
		}
		for _, version := range proVersions[language.Code] {
			id := fmt.Sprintf("Kroko-%s-Pro-32-L-Streaming-%03d.data", language.Code, version)
			models = append(models, Model{ID: id, Language: language.Name, Label: fmt.Sprintf("Pro 32-L · %03d", version), Pro: true})
		}
	}
	return models
}()

// Models returns a copy of the supported model catalog in display order.
func Models() []Model {
	return append([]Model(nil), catalog...)
}

// ModelForID resolves a catalog filename or a portable configuration alias.
func ModelForID(id string) (Model, error) {
	switch id {
	case "", "64":
		id = defaultModel
	case "128":
		id = "Kroko-IT-Community-128-L-Streaming-001.data"
	case "pro32":
		id = "Kroko-IT-Pro-32-L-Streaming-001.data"
	}
	for _, model := range catalog {
		if model.ID == id {
			return model, nil
		}
	}
	return Model{}, fmt.Errorf("unknown Kroko model: %q", id)
}

// Path returns the archive location relative to the portable application.
func (model Model) Path(base string) string {
	if model.ID == "Kroko-IT-Pro-32-L-Streaming-001.data" {
		return filepath.Join(base, "models", "kroko-it", "pro-32", model.ID)
	}
	return filepath.Join(base, "models", "kroko", model.ID)
}

// URL selects the Community or licensed-model download source.
func (model Model) URL() string {
	if model.Pro {
		return "https://download.kroko.ai/models/" + model.ID
	}
	return "https://huggingface.co/Banafo/Kroko-ASR/resolve/main/" + model.ID
}

// Cached checks that the archive has a completed-download verification marker.
// The known Italian Pro archive is also accepted using its size and header.
func (model Model) Cached(base string) bool {
	path := model.Path(base)
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	// The Italian Pro archive also has a known canonical size.
	if model.ID == "Kroko-IT-Pro-32-L-Streaming-001.data" && info.Size() == 155850622 {
		return validModelHeader(path, true) == nil
	}
	var record struct {
		Size   int64
		SHA256 string
	}
	raw, err := os.ReadFile(path + ".verified")
	return err == nil && json.Unmarshal(raw, &record) == nil &&
		info.Size() > 0 && info.Size() == record.Size &&
		len(record.SHA256) == 64 && (model.Pro || record.SHA256 == model.checksum)
}

// validModelHeader bounds header allocation and verifies the archive license.
func validModelHeader(path string, pro bool) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	var length uint32
	if err := binary.Read(file, binary.LittleEndian, &length); err != nil {
		return err
	}
	if length == 0 || length > 1<<20 {
		return errors.New("invalid Kroko header")
	}
	raw := make([]byte, length)
	if _, err := io.ReadFull(file, raw); err != nil {
		return err
	}
	var header map[string]json.RawMessage
	if err := json.Unmarshal(raw, &header); err != nil {
		return err
	}
	free := string(header["free"])
	if free != fmt.Sprint(!pro) && free != fmt.Sprintf("%q", fmt.Sprint(!pro)) {
		return errors.New("unexpected Kroko model license in header")
	}
	return nil
}

// DownloadModel publishes an archive only after its size, checksum and license
// header have been verified. Cancellation leaves the previous cache untouched.
func DownloadModel(ctx context.Context, client *http.Client, url, path string, model Model, progress func(int64, int64)) error {
	if progress == nil {
		progress = func(int64, int64) {}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("model download: HTTP %d", response.StatusCode)
	}
	if response.ContentLength > maxModelBytes {
		return errors.New("Kroko model exceeds the size limit")
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".kroko-*.download")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()

	hash := sha256.New()
	var count int64
	progress(0, response.ContentLength)
	last := time.Now()
	buffer := make([]byte, 128*1024)
	writer := io.MultiWriter(file, hash)
	for {
		n, readErr := response.Body.Read(buffer)
		if n > 0 {
			count += int64(n)
			if count > maxModelBytes {
				return errors.New("Kroko model exceeds the size limit")
			}
			if _, err := writer.Write(buffer[:n]); err != nil {
				return err
			}
			if time.Since(last) >= 500*time.Millisecond {
				progress(count, response.ContentLength)
				last = time.Now()
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return readErr
		}
	}
	if count == 0 || response.ContentLength >= 0 && count != response.ContentLength {
		return errors.New("incomplete Kroko model download")
	}
	sum := hex.EncodeToString(hash.Sum(nil))
	if model.checksum != "" && sum != model.checksum {
		return errors.New("Kroko model SHA-256 mismatch")
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := validModelHeader(file.Name(), model.Pro); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return err
	}
	marker, _ := json.Marshal(struct {
		Size   int64
		SHA256 string
	}{count, sum})
	if err := os.WriteFile(path+".verified", marker, 0600); err != nil {
		return err
	}
	progress(count, count)
	return nil
}
