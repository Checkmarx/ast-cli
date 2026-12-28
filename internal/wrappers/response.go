package wrappers

import (
	"encoding/json"
	"net/http"

	"github.com/pkg/errors"
)

const (
	failedToParseErr = "Failed to parse error response"
)

func handleScanResponseWithNoBody(resp *http.Response, err error,
	successStatusCode int) (*ErrorModel, error) {
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(resp.Body)

	switch resp.StatusCode {
	case http.StatusBadRequest, http.StatusInternalServerError, http.StatusNotFound:
		errorModel := ErrorModel{}
		err = decoder.Decode(&errorModel)
		if err != nil {
			return nil, errors.Wrapf(err, failedToParseErr)
		}
		return &errorModel, nil
	case successStatusCode:
		return nil, nil

	default:
		return nil, errors.Errorf("response status code %d", resp.StatusCode)
	}
}

func handleScanResponseWithBody(resp *http.Response, err error,
	successStatusCode int) (*ScanResponseModel, *ErrorModel, error) {
	if err != nil {
		return nil, nil, err
	}
	decoder := json.NewDecoder(resp.Body)

	switch resp.StatusCode {
	case http.StatusBadRequest, http.StatusInternalServerError:
		errorModel := ErrorModel{}
		err = decoder.Decode(&errorModel)
		if err != nil {
			return responseScanParsingFailed(err)
		}
		return nil, &errorModel, nil
	case successStatusCode:
		model := ScanResponseModel{}
		err = decoder.Decode(&model)
		if err != nil {
			return responseScanParsingFailed(err)
		}

		return &model, nil, nil
	case http.StatusNotFound:
		return nil, nil, errors.Errorf("scan not found")
	default:
		return nil, nil, errors.Errorf("response status code %d", resp.StatusCode)
	}
}

// handleScanCreateResponse parses the response of a scan creation. The scans service explains a 403 or 503
// rejection of a new scan in the body (e.g. a missing license), so it is returned as an error model; a body
// that is not an error model (e.g. a gateway page) keeps the status code error. Every other response is
// handled as by handleScanResponseWithBody. Only scan creation uses it, so no other 403 changes.
func handleScanCreateResponse(resp *http.Response, err error) (*ScanResponseModel, *ErrorModel, error) {
	if err == nil && (resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusServiceUnavailable) {
		errorModel := ErrorModel{}
		if decodeErr := json.NewDecoder(resp.Body).Decode(&errorModel); decodeErr != nil || errorModel.Message == "" {
			return nil, nil, errors.Errorf("response status code %d", resp.StatusCode)
		}
		return nil, &errorModel, nil
	}
	return handleScanResponseWithBody(resp, err, http.StatusCreated)
}

func handleProjectResponseWithNoBody(resp *http.Response, err error,
	successStatusCode int) (*ErrorModel, error) {
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(resp.Body)

	switch resp.StatusCode {
	case http.StatusBadRequest, http.StatusInternalServerError:
		errorModel := ErrorModel{}
		err = decoder.Decode(&errorModel)
		if err != nil {
			return nil, errors.Wrapf(err, failedToParseErr)
		}
		return &errorModel, nil
	case successStatusCode:
		return nil, nil

	default:
		return nil, errors.Errorf("response status code %d", resp.StatusCode)
	}
}

func handleProjectResponseWithBody(resp *http.Response, err error,
	successStatusCode int) (*ProjectResponseModel, *ErrorModel, error) {
	if err != nil {
		return nil, nil, err
	}
	decoder := json.NewDecoder(resp.Body)

	defer func() {
		if err == nil {
			_ = resp.Body.Close()
		}
	}()

	switch resp.StatusCode {
	case http.StatusBadRequest, http.StatusInternalServerError:
		errorModel := ErrorModel{}
		err = decoder.Decode(&errorModel)
		if err != nil {
			return responseProjectParsingFailed(err)
		}
		return nil, &errorModel, nil
	case http.StatusNotFound:
		return nil, nil, errors.Errorf("project not found")
	case http.StatusForbidden:
		return nil, nil, errors.Errorf("forbidden action")
	case successStatusCode:
		model := ProjectResponseModel{}
		err = decoder.Decode(&model)
		if err != nil {
			return responseProjectParsingFailed(err)
		}
		return &model, nil, nil

	default:
		return nil, nil, errors.Errorf("response status code %d", resp.StatusCode)
	}
}

func responseScanParsingFailed(err error) (*ScanResponseModel, *ErrorModel, error) {
	msg := "Failed to parse scan response"
	return nil, nil, errors.Wrapf(err, msg)
}
func responseProjectParsingFailed(err error) (*ProjectResponseModel, *ErrorModel, error) {
	msg := "Failed to parse project response"
	return nil, nil, errors.Wrapf(err, msg)
}
