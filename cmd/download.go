package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/hasura/go-graphql-client"
	"github.com/spf13/cobra"
)

var graphqlEndPoint = "https://api.ardaudiothek.de/graphql"

type QueryType int64

const (
	Episode QueryType = iota
	Collection
	Program
	Unknown
)

type File struct {
	url      string
	fileName string
}

var nonAlphanumericRegex = regexp.MustCompile(`[^a-zA-Z0-9 äÄöÖüÜ\-\_]+`)

var (
	programPattern    = regexp.MustCompile(`^https:\/\/(?:www\.)?(?:ardaudiothek|ardsounds)\.de\/sendung\/(?:.*\/)?(urn:ard:[a-zA-Z0-9:_-]+|\d+)$`)
	collectionPattern = regexp.MustCompile(`^https:\/\/(?:www\.)?(?:ardaudiothek|ardsounds)\.de\/sammlung\/(?:.*\/)?(urn:ard:[a-zA-Z0-9:_-]+|\d+)$`)
	episodePattern    = regexp.MustCompile(`^https:\/\/(?:www\.)?(?:ardaudiothek|ardsounds)\.de\/episode\/(?:.*\/)?(urn:ard:[a-zA-Z0-9:_-]+|\d+)$`)
)

func toFileName(episodeTitle string, programTitle string) string {
	value := programTitle + "_-_" + episodeTitle
	return strings.Replace(nonAlphanumericRegex.ReplaceAllString(strings.Replace(value, "/", "_", -1), ""), " ", "_", -1)
}

func downloadFile(file File, targetDirectory string) (err error) {
	fileExtension := filepath.Ext(path.Base(file.url))
	filePath := filepath.Join(targetDirectory, file.fileName+fileExtension)

	out, createFileErr := os.Create(filePath)
	if createFileErr != nil {
		return createFileErr
	}
	defer out.Close()

	httpResponse, httpErr := http.Get(file.url)
	if httpErr != nil {
		return httpErr
	}
	defer httpResponse.Body.Close()

	if httpResponse.StatusCode != http.StatusOK {
		return fmt.Errorf("Bad HTTP status: %s", httpResponse.Status)
	}

	_, copyError := io.Copy(out, httpResponse.Body)
	if copyError != nil {
		return copyError
	}

	return nil
}

func pickEpisodeTitle(nodeTitle, audioTitle string) string {
	if nodeTitle != "" {
		return nodeTitle
	}
	return audioTitle
}

func extractDownloadUrls(items ItemsConnection) []File {
	var files []File

	for _, node := range items.Nodes {
		for _, audio := range node.Audios {
			if audio.DownloadUrl != "" {
				title := pickEpisodeTitle(node.Title, audio.Title)
				files = append(files, File{url: audio.DownloadUrl, fileName: toFileName(title, node.ProgramSet.Title)})
			}
		}
	}

	return files
}

func extractQueryId(rawURL string) (string, QueryType) {
	normalizedUrl := strings.SplitN(rawURL, "?", 2)[0]
	normalizedUrl = strings.TrimSuffix(normalizedUrl, "/")

	if matches := programPattern.FindStringSubmatch(normalizedUrl); matches != nil {
		return matches[1], Program
	}
	if matches := collectionPattern.FindStringSubmatch(normalizedUrl); matches != nil {
		return matches[1], Collection
	}
	if matches := episodePattern.FindStringSubmatch(normalizedUrl); matches != nil {
		return matches[1], Episode
	}

	return "", Unknown
}

type ItemsConnection struct {
	PageInfo struct {
		HasNextPage bool
		EndCursor   string
	}
	Nodes []struct {
		Title      string
		ProgramSet struct {
			Title string
		}
		Audios []struct {
			Title       string
			DownloadUrl string
		}
	}
}

type ProgramResponse struct {
	Result struct {
		Items ItemsConnection
	}
}

type CollectionResponse struct {
	Result struct {
		Items ItemsConnection
	}
}

func getProgramUrls(queryId string) ([]File, error) {
	query := `query ProgramSetEpisodesQuery($id: ID!, $count: Int!, $cursor: Cursor) {
		result: programSet(id: $id) {
			items(
				first: $count
				after: $cursor
				orderBy: PUBLISH_DATE_DESC
				filter: { isPublished: { equalTo: true } }
			) {
				pageInfo {
					hasNextPage
					endCursor
				}
				nodes {
					title
					programSet {
						title
					}
					audios {
						title
						downloadUrl
					}
				}
			}
		}
  	}`

	var allFiles []File
	var cursor *string

	for {
		variables := map[string]interface{}{
			"id":     queryId,
			"count":  100,
			"cursor": cursor,
		}

		var response ProgramResponse
		if err := sendGraphQlQuery(query, variables, &response); err != nil {
			return nil, err
		}

		allFiles = append(allFiles, extractDownloadUrls(response.Result.Items)...)

		if !response.Result.Items.PageInfo.HasNextPage || response.Result.Items.PageInfo.EndCursor == "" {
			break
		}
		next := response.Result.Items.PageInfo.EndCursor
		cursor = &next
	}

	return allFiles, nil
}

func getCollectionUrls(queryId string) ([]File, error) {
	query := `query EpisodesQuery($id: ID!, $limit: Int!, $offset: Int!) {
		result: editorialCollection(id: $id, offset: $offset, limit: $limit) {
			items {
				pageInfo {
					hasNextPage
					endCursor
				}
				nodes {
					title
					programSet {
						title
					}
					audios {
						title
						downloadUrl
					}
				}
			}
		}
	}`

	var allFiles []File
	offset := 0
	const pageSize = 100

	for {
		variables := map[string]interface{}{
			"id":     queryId,
			"offset": offset,
			"limit":  pageSize,
		}

		var response CollectionResponse
		if err := sendGraphQlQuery(query, variables, &response); err != nil {
			return nil, err
		}

		allFiles = append(allFiles, extractDownloadUrls(response.Result.Items)...)

		if len(response.Result.Items.Nodes) < pageSize {
			break
		}
		offset += pageSize
	}

	return allFiles, nil
}

func getEpisodeUrls(queryId string) ([]File, error) {
	type ItemResponse struct {
		Result struct {
			Title      string
			ProgramSet struct {
				Title string
			}
			Audios []struct {
				Title       string
				DownloadUrl *string
			}
		}
	}

	query := `query EpisodeQuery($id: ID!) {
		result: item(id: $id) {
			title
			programSet {
				title
			}
		  	audios {
				title
				downloadUrl
		  	}
		}
	}`
	variables := map[string]interface{}{
		"id": queryId,
	}

	var response ItemResponse
	if err := sendGraphQlQuery(query, variables, &response); err != nil {
		return nil, err
	}

	var files []File
	for _, audio := range response.Result.Audios {
		if audio.DownloadUrl != nil && *audio.DownloadUrl != "" {
			title := pickEpisodeTitle(response.Result.Title, audio.Title)
			files = append(files, File{url: *audio.DownloadUrl, fileName: toFileName(title, response.Result.ProgramSet.Title)})
		}
	}

	return files, nil
}

func sendGraphQlQuery(query string, variables map[string]interface{}, response interface{}) error {
	client := graphql.NewClient(graphqlEndPoint, nil)

	rawGraphqlResponse, graphQlErr := client.ExecRaw(context.Background(), query, variables)
	if graphQlErr != nil {
		return graphQlErr
	}

	if jsonError := json.Unmarshal(rawGraphqlResponse, &response); jsonError != nil {
		return jsonError
	}

	return nil
}

func getDownloadUrls(url string) ([]File, error) {
	queryId, queryType := extractQueryId(url)

	switch queryType {
	case Episode:
		return getEpisodeUrls(queryId)

	case Collection:
		return getCollectionUrls(queryId)

	case Program:
		return getProgramUrls(queryId)

	default:
		return nil, fmt.Errorf("URL is not supported: %s", url)
	}
}

var DownloadCmd = &cobra.Command{
	Use:   "download [URL] [targetDirectory]",
	Short: "Download all episodes of a program/collection or an individual episode in the ARD Audiothek / ARD Sounds.",
	Long:  "Download all episodes of a program/collection or an individual episode in the ARD Audiothek / ARD Sounds.",
	Args:  cobra.ExactArgs(2),
	Run: func(cmd *cobra.Command, args []string) {
		run(args[0], args[1])
	},
}

func run(url string, targetDirectory string) {
	files, err := getDownloadUrls(url)

	if err != nil {
		panic(err)
	}

	for _, file := range files {
		downloadErr := downloadFile(file, targetDirectory)

		if downloadErr != nil {
			fmt.Printf("Downloading file %s failed with error: %v\n", file.url, downloadErr)
		}
	}
}
