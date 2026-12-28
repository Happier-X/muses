package metadata

import "muses/mygo-client/internal/contract"

func DownloadName(artist, title string) string { return fileBase(artist, title) }

func DesktopQualityReport(format, key string, inspection *contract.DownloadInspection) contract.DownloadQualityReport {
	args := object{"key": key, "label": contract.QualityLabel(key), "format": format}
	for _, q := range contract.Qualities {
		if q.Key == key {
			args["selected"] = q.Name
			break
		}
	}
	if inspection != nil && inspection.Quality != nil {
		args["actual"] = as[object](inspection.Quality)
	}
	return as[contract.DownloadQualityReport](qualityReport(args))
}
