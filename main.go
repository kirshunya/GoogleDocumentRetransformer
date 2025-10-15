package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	"google.golang.org/api/docs/v1"
	"google.golang.org/api/drive/v3"
	"google.golang.org/api/option"
	"net/http"
)

// ================= OAuth и ID =======================
func readIDAndToken(filename string) (string, string) {
	f, err := os.Open(filename)
	if err != nil {
		log.Fatalf("Не удалось открыть %s: %v", filename, err)
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	lines := []string{}
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	if len(lines) < 1 {
		log.Fatalf("Файл %s пустой", filename)
	}
	docID := strings.TrimSpace(lines[0])
	token := ""
	if len(lines) >= 2 {
		token = strings.TrimSpace(lines[1])
	}
	return docID, token
}

func saveIDAndToken(filename, docID, token string) {
	content := docID + "\n" + token
	err := os.WriteFile(filename, []byte(content), 0600)
	if err != nil {
		log.Fatalf("Ошибка записи в %s: %v", filename, err)
	}
}

func getTokenFromWeb(config *oauth2.Config) string {
	authURL := config.AuthCodeURL("state-token", oauth2.AccessTypeOffline)
	fmt.Printf("Открой ссылку в браузере и вставь код авторизации:\n%v\n", authURL)
	fmt.Print("Код: ")
	var code string
	fmt.Scan(&code)
	tok, err := config.Exchange(context.Background(), code)
	if err != nil {
		log.Fatalf("Ошибка получения токена: %v", err)
	}
	return tok.AccessToken
}

func getClient(config *oauth2.Config, tokenStr string) *http.Client {
	tok := &oauth2.Token{AccessToken: tokenStr}
	return config.Client(context.Background(), tok)
}

// ================= Чтение data.json =======================
func readDataFile(filename string) map[string]string {
	data, err := os.ReadFile(filename)
	if err != nil {
		log.Fatalf("Не удалось прочитать %s: %v", filename, err)
	}
	result := map[string]string{}
	err = json.Unmarshal(data, &result)
	if err != nil {
		log.Fatalf("Ошибка парсинга JSON из %s: %v", filename, err)
	}
	return result
}

// ================= Основной код =======================
func main() {
	const idFile = "id.txt"
	const dataFile = "data.json"

	cred, err := os.ReadFile("credentials.json")
	if err != nil {
		log.Fatalf("Не удалось прочитать credentials.json: %v", err)
	}

	// Используем несколько scopes для Docs и Drive
	scopes := []string{docs.DocumentsScope, drive.DriveScope}
	config, err := google.ConfigFromJSON(cred, scopes...)
	if err != nil {
		log.Fatalf("Ошибка конфигурации OAuth: %v", err)
	}

	docID, token := readIDAndToken(idFile)
	client := getClient(config, token)

	// Создаем сервисы для Docs и Drive
	docsSrv, err := docs.NewService(context.Background(), option.WithHTTPClient(client))
	if err != nil {
		log.Fatalf("Ошибка создания Docs сервиса: %v", err)
	}

	driveSrv, err := drive.NewService(context.Background(), option.WithHTTPClient(client))
	if err != nil {
		log.Fatalf("Ошибка создания Drive сервиса: %v", err)
	}

	// Проверка токена через Docs
	_, err = docsSrv.Documents.Get(docID).Do()
	if err != nil {
		fmt.Println("Токен недействителен или отсутствует, нужно авторизоваться заново")
		token = getTokenFromWeb(config)
		saveIDAndToken(idFile, docID, token)
		client = getClient(config, token)
		docsSrv, _ = docs.NewService(context.Background(), option.WithHTTPClient(client))
		driveSrv, _ = drive.NewService(context.Background(), option.WithHTTPClient(client))
	}

	// Проверка токена через Drive
	_, err = driveSrv.Files.Get(docID).Fields("id").Do()
	if err != nil {
		fmt.Println("Токен не имеет доступа к Drive API, нужно авторизоваться заново")
		token = getTokenFromWeb(config)
		saveIDAndToken(idFile, docID, token)
		client = getClient(config, token)
		docsSrv, _ = docs.NewService(context.Background(), option.WithHTTPClient(client))
		driveSrv, _ = drive.NewService(context.Background(), option.WithHTTPClient(client))
	}

	// Копируем документ целиком через Drive API для точной копии
	newFile, err := driveSrv.Files.Copy(docID, &drive.File{Name: "Copy of Document"}).Do()
	if err != nil {
		log.Fatalf("Ошибка копирования документа: %v", err)
	}
	newDocID := newFile.Id
	fmt.Printf("Создан новый документ: %s (ID: %s)\n", newFile.Name, newDocID)

	dataMap := readDataFile(dataFile)

	// Генерируем запросы на замену плейсхолдеров
	requests := []*docs.Request{}
	for key, value := range dataMap {
		req := &docs.Request{
			ReplaceAllText: &docs.ReplaceAllTextRequest{
				ContainsText: &docs.SubstringMatchCriteria{
					Text:      "{" + key + "}",
					MatchCase: false,
				},
				ReplaceText: value,
			},
		}
		requests = append(requests, req)
	}

	if len(requests) > 0 {
		_, err := docsSrv.Documents.BatchUpdate(newDocID, &docs.BatchUpdateDocumentRequest{
			Requests: requests,
		}).Do()
		if err != nil {
			log.Fatalf("Ошибка обновления нового документа: %v", err)
		}
	}

	fmt.Println("Документ полностью скопирован с заменой плейсхолдеров!")
	fmt.Printf("Ссылка на новый документ: https://docs.google.com/document/d/%s/edit\n", newDocID)
}
