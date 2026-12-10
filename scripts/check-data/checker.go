package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"

	"github.com/ockendenjo/pub-db/types"
)

var (
	changingBeers = regexp.MustCompile(`serves (\d+) changing`)
	regBeers      = regexp.MustCompile(`(\d+) regular`)
)

const caskStr = "cloudfront.net/camra-experience/content/beer-containers/cask-ale-venues.webp"

type checker struct {
	httpClient *http.Client
	logger     *slog.Logger
}

func (c *checker) checkPub(pub *types.Pub) error {
	idStr := strconv.Itoa(pub.CamraID)

	urlStr, err := url.JoinPath("https://camra.org.uk/pubs/", url.PathEscape(idStr))
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, urlStr, nil)
	if err != nil {
		return err
	}
	res, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer func() {
		_ = res.Body.Close()
	}()

	if res.StatusCode != http.StatusOK {
		c.logger.Info("Non-200 status code", "pub", pub.Name, "statusCode", res.StatusCode)
		return nil
	}

	b, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}

	hasChanges, err := c.applyUpdaters(pub, urlStr, b)
	if err != nil {
		return err
	}

	if pub.RealAles > pub.NumBeers {
		pub.RealAles = pub.NumBeers
	}

	if !hasChanges {
		c.logger.Debug("Pub has no changes", "pub", pub.Name, "url", urlStr)
	}

	return nil
}

func (c *checker) applyUpdaters(pub *types.Pub, urlStr string, b []byte) (bool, error) {
	updaters := []updater{
		c.updateNumBeers,
		c.updateCaskStatus,
	}
	hasChanges := false
	for _, updateFn := range updaters {
		changed, err := updateFn(pub, urlStr, b)
		if err != nil {
			return false, err
		}
		hasChanges = hasChanges || changed
	}
	return hasChanges, nil
}

func (c *checker) updateCaskStatus(pub *types.Pub, urlStr string, b []byte) (bool, error) {
	hasCask := bytes.Contains(b, []byte(caskStr))
	hasChanges := false
	if hasCask != pub.HasRealAle {
		c.logger.Info("Real ale status changed", "pub", pub.Name, "realAle", hasCask)
		pub.HasRealAle = hasCask
		hasChanges = true
	}
	return hasChanges, nil
}

func (c *checker) updateNumBeers(pub *types.Pub, urlStr string, b []byte) (bool, error) {
	count := 0

	regMatch := regBeers.FindStringSubmatch(string(b))
	if len(regMatch) > 1 {
		regCount, err := strconv.Atoi(regMatch[1])
		if err != nil {
			return false, err
		}
		count += regCount
	}

	chgMatch := changingBeers.FindStringSubmatch(string(b))
	if len(chgMatch) > 1 {
		chgCount, err := strconv.Atoi(chgMatch[1])
		if err != nil {
			return false, err
		}
		count += chgCount
	}

	hasChanges := false
	if count != pub.NumBeers {
		c.logger.Info("Num beers changed", "pub", pub.Name, "oldCount", pub.NumBeers, "newCount", count)
		pub.NumBeers = count
		hasChanges = true
	}
	return hasChanges, nil
}

type updater func(pub *types.Pub, urlStr string, b []byte) (bool, error)
