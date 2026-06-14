package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

const storageDir = "./mnt/storage"

type ResponseMessage struct {
	Message string `json:"message"`
	Status  int    `json:"status"`
}

type BlobMetadata struct {
	ID           string    `json:"id"`
	OriginalName string    `json:"original_name"`
	StoredName   string    `json:"stored_name"`
	MimeType     string    `json:"mime_type"`
	Extension    string    `json:"extension"`
	SizeBytes    int64     `json:"size_bytes"`
	CreatedAt    time.Time `json:"created_at"`
}

func homeRouteHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(ResponseMessage{Message: "abs > abku blob store", Status: http.StatusOK})
}

func healthCheckhandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	if err := db.PingContext(ctx); err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(ResponseMessage{Message: "Database disconnected", Status: 500})
		return
	}
	_ = json.NewEncoder(w).Encode(ResponseMessage{Message: "Database connected", Status: 200})
}

func uploadFileHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	r.Body = http.MaxBytesReader(w, r.Body, 10<<20)
	if err := r.ParseMultipartForm(10 << 20); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(ResponseMessage{Message: "File size exceeds 10MB limit or invalid form", Status: http.StatusBadRequest})
		return
	}

	file, fileHeader, err := r.FormFile("file")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(ResponseMessage{Message: "Missing 'file' key inside form body data", Status: http.StatusBadRequest})
		return
	}
	defer file.Close()

	buffer := make([]byte, 512)
	n, err := file.Read(buffer)
	if err != nil && err != io.EOF {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}

	detectedMimeType := http.DetectContentType(buffer[:n])
	if !strings.HasPrefix(detectedMimeType, "image/") {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(ResponseMessage{Message: "Validation failed: Only image file uploads are allowed", Status: http.StatusBadRequest})
		return
	}

	_, _ = file.Seek(0, io.SeekStart)

	originalName := fileHeader.Filename
	extension := filepath.Ext(originalName)
	blobID := uuid.New()
	storedName := fmt.Sprintf("%s%s", blobID.String(), extension)
	finalDiskPath := filepath.Join(storageDir, storedName)

	dst, err := os.Create(finalDiskPath)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}

	hashCalculator := sha256.New()
	teeStream := io.TeeReader(file, hashCalculator)

	_, err = io.Copy(dst, teeStream)
	if err != nil {
		dst.Close()
		_ = os.Remove(finalDiskPath)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	dst.Close()

	checksum := hex.EncodeToString(hashCalculator.Sum(nil))
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	insertQuery := `
        INSERT INTO blobs (id, original_name, stored_name, mime_type, extension, size_bytes, disk_path, sha256)
        VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
        RETURNING created_at;`

	var createdAt time.Time
	err = db.QueryRowContext(ctx, insertQuery, blobID, originalName, storedName, detectedMimeType, extension, fileHeader.Size, finalDiskPath, checksum).Scan(&createdAt)
	if err != nil {
		_ = os.Remove(finalDiskPath)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(BlobMetadata{
		ID:           blobID.String(),
		OriginalName: originalName,
		StoredName:   storedName,
		MimeType:     detectedMimeType,
		Extension:    extension,
		SizeBytes:    fileHeader.Size,
		CreatedAt:    createdAt,
	})
}

func getFileHandler(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	idStr := vars["id"]

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	var diskPath, mimeType, sha256Checksum string
	query := `SELECT disk_path, mime_type, sha256 FROM blobs WHERE id = $1 AND deleted_at IS NULL;`
	err := db.QueryRowContext(ctx, query, idStr).Scan(&diskPath, &mimeType, &sha256Checksum)

	if err == sql.ErrNoRows {
		w.WriteHeader(http.StatusNotFound)
		return
	} else if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}

	fileInfo, err := os.Stat(diskPath)
	if os.IsNotExist(err) {
		w.WriteHeader(http.StatusGone)
		return
	}

	file, err := os.Open(diskPath)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	defer file.Close()

	w.Header().Set("ETTag", fmt.Sprintf(`"%s"`, sha256Checksum))
	w.Header().Set("Cache-Control", "public, max-age=31536000")

	if r.Header.Get("If-None-Match") == fmt.Sprintf(`"%s"`, sha256Checksum) {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("Content-Length", fmt.Sprintf("%d", fileInfo.Size()))
	_, _ = io.Copy(w, file)
}