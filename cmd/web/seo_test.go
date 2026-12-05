package main

import (
	"fmt"
	"image"
	_ "image/jpeg"
	"net/http"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestPublicPagesHavePageSpecificCanonicalURLs(t *testing.T) {
	app, _ := newTestApplication(t)
	tests := []struct {
		path      string
		canonical string
	}{
		{"/", "https://tabirianalytics.com/"},
		{"/digital-employees", "https://tabirianalytics.com/digital-employees"},
		{"/operational-assessment", "https://tabirianalytics.com/operational-assessment"},
		{"/penetration-testing", "https://tabirianalytics.com/penetration-testing"},
		{"/rapid-exposure-triage", "https://tabirianalytics.com/rapid-exposure-triage"},
		{"/managed-cybersecurity-services", "https://tabirianalytics.com/managed-cybersecurity-services"},
		{"/cybersecurity-insurance", "https://tabirianalytics.com/cybersecurity-insurance"},
		{"/data-protection", "https://tabirianalytics.com/data-protection"},
		{"/case-studies", "https://tabirianalytics.com/case-studies"},
		{"/channel-partners", "https://tabirianalytics.com/channel-partners"},
		{"/capability-statement", "https://tabirianalytics.com/capability-statement"},
		{"/blog", "https://tabirianalytics.com/blog"},
		{"/about", "https://tabirianalytics.com/about"},
		{"/contact", "https://tabirianalytics.com/contact"},
		{"/partner-contact", "https://tabirianalytics.com/partner-contact"},
		{"/newsletter", "https://tabirianalytics.com/newsletter"},
		{"/automation-assessment", "https://tabirianalytics.com/automation-assessment"},
		{"/privacy-policy", "https://tabirianalytics.com/privacy-policy"},
		{"/terms-of-service", "https://tabirianalytics.com/terms-of-service"},
		{"/security-disclosure", "https://tabirianalytics.com/security-disclosure"},
	}

	for _, test := range tests {
		t.Run(test.path, func(t *testing.T) {
			response := getPage(app, test.path)
			if response.Code != http.StatusOK {
				t.Fatalf("got status %d, want %d", response.Code, http.StatusOK)
			}

			canonicalTag := fmt.Sprintf(`<link rel="canonical" href="%s">`, test.canonical)
			openGraphTag := fmt.Sprintf(`<meta property="og:url" content="%s">`, test.canonical)
			if strings.Count(response.Body.String(), canonicalTag) != 1 {
				t.Errorf("response must contain exactly one canonical tag for %s", test.canonical)
			}
			if strings.Count(response.Body.String(), openGraphTag) != 1 {
				t.Errorf("response must contain exactly one Open Graph URL for %s", test.canonical)
			}
		})
	}
}

func TestSolutionPagesHaveHeroAndSocialImages(t *testing.T) {
	app, _ := newTestApplication(t)
	tests := []struct {
		path, hero, social, contentType string
	}{
		{"/digital-employees", "/static/images/digital-employees-hero.avif", "/static/images/digital-employees-hero.jpg", "image/jpeg"},
		{"/operational-assessment", "/static/images/operational-assessment-hero.avif", "/static/images/operational-assessment-hero.jpg", "image/jpeg"},
		{"/penetration-testing", "/static/images/penetration-testing-hero.avif", "/static/images/penetration-testing-hero.jpg", "image/jpeg"},
		{"/managed-cybersecurity-services", "/static/images/managed-cybersecurity-services-hero.avif", "/static/images/managed-cybersecurity-services-hero.jpg", "image/jpeg"},
		{"/cybersecurity-insurance", "/static/images/cybersecurity-insurance-hero.avif", "/static/images/cybersecurity-insurance-hero.jpg", "image/jpeg"},
	}

	for _, test := range tests {
		t.Run(test.path, func(t *testing.T) {
			response := getPage(app, test.path)
			if response.Code != http.StatusOK {
				t.Fatalf("page status = %d, want %d", response.Code, http.StatusOK)
			}
			body := response.Body.String()
			heroStart := strings.Index(body, `<section class="page-hero"`)
			if heroStart == -1 {
				t.Fatal("page has no hero section")
			}
			heroEnd := strings.Index(body[heroStart:], "</section>")
			if heroEnd == -1 {
				t.Fatal("hero section is not closed")
			}
			hero := body[heroStart : heroStart+heroEnd]
			for _, expected := range []string{`class="hero-split"`, `src="` + test.hero + `"`, `fetchpriority="high"`} {
				if !strings.Contains(hero, expected) {
					t.Errorf("hero does not contain %q", expected)
				}
			}
			doc, err := html.Parse(strings.NewReader(hero + "</section>"))
			if err != nil {
				t.Fatalf("parse hero: %v", err)
			}
			var split *html.Node
			var findSplit func(*html.Node)
			findSplit = func(node *html.Node) {
				for _, attr := range node.Attr {
					if attr.Key == "class" && attr.Val == "hero-split" {
						split = node
					}
				}
				for child := node.FirstChild; child != nil; child = child.NextSibling {
					findSplit(child)
				}
			}
			findSplit(doc)
			if split == nil {
				t.Fatal("hero split not found")
			}
			children := map[string]bool{}
			for child := split.FirstChild; child != nil; child = child.NextSibling {
				for _, attr := range child.Attr {
					if attr.Key == "class" {
						children[attr.Val] = true
					}
				}
			}
			if !children["hero-split__copy"] || !children["hero-split__visual"] {
				t.Error("hero copy and visual must be direct children of the split layout")
			}
			imageURL := "https://tabirianalytics.com" + test.social
			for _, expected := range []string{
				`<meta property="og:image" content="` + imageURL + `">`,
				`<meta name="twitter:image" content="` + imageURL + `">`,
				`<meta name="twitter:card" content="summary_large_image">`,
			} {
				if strings.Count(body, expected) != 1 {
					t.Errorf("page must contain exactly one %q", expected)
				}
			}
			heroResponse := getPage(app, test.hero)
			if heroResponse.Code != http.StatusOK || heroResponse.Header().Get("Content-Type") != "image/avif" {
				t.Errorf("hero image: status = %d, content type = %q", heroResponse.Code, heroResponse.Header().Get("Content-Type"))
			}
			socialResponse := getPage(app, test.social)
			if socialResponse.Code != http.StatusOK || socialResponse.Header().Get("Content-Type") != test.contentType {
				t.Fatalf("social image: status = %d, content type = %q", socialResponse.Code, socialResponse.Header().Get("Content-Type"))
			}
			config, _, err := image.DecodeConfig(socialResponse.Body)
			if err != nil {
				t.Errorf("social image cannot be decoded: %v", err)
			} else if config.Width < 1200 || config.Height < 630 {
				t.Errorf("social image dimensions = %dx%d, want at least 1200x630", config.Width, config.Height)
			}
		})
	}
}

func TestHomepageHasRelevantSocialMetadata(t *testing.T) {
	app, _ := newTestApplication(t)
	response := getPage(app, "/")
	body := response.Body.String()

	title := "Secure AI-Powered Digital Employees | Tabiri Analytics"
	if !strings.Contains(body, `<meta property="og:title" content="`+title+`">`) {
		t.Errorf("homepage does not contain the expected Open Graph title")
	}
	if !strings.Contains(body, `<meta name="twitter:title" content="`+title+`">`) {
		t.Errorf("homepage does not contain the expected Twitter title")
	}
}

func TestMobileNavigationIncludesAboutUs(t *testing.T) {
	app, _ := newTestApplication(t)
	body := getPage(app, "/").Body.String()
	mobileNavStart := strings.Index(body, `id="mobile-nav-panel"`)
	if mobileNavStart < 0 {
		t.Fatal("homepage is missing the mobile navigation panel")
	}
	mobileNavEnd := strings.Index(body[mobileNavStart:], "</div>\n    </div>\n</nav>")
	if mobileNavEnd < 0 {
		t.Fatal("could not locate the end of the mobile navigation panel")
	}
	mobileNav := body[mobileNavStart : mobileNavStart+mobileNavEnd]
	if !strings.Contains(mobileNav, `href="/about">About Us</a>`) {
		t.Error("mobile navigation panel does not include About Us")
	}
}

func TestNotFoundPageDoesNotUseHomepageAsCanonical(t *testing.T) {
	app, _ := newTestApplication(t)
	response := getPage(app, "/missing-page")

	if response.Code != http.StatusNotFound {
		t.Fatalf("got status %d, want %d", response.Code, http.StatusNotFound)
	}
	if strings.Contains(response.Body.String(), `rel="canonical"`) ||
		strings.Contains(response.Body.String(), `property="og:url"`) {
		t.Error("not-found page should not claim the homepage as its canonical URL")
	}
}

func TestFooterLegalLinksRenderDraftPages(t *testing.T) {
	app, _ := newTestApplication(t)
	tests := []string{"/privacy-policy", "/terms-of-service", "/security-disclosure"}

	footer := getPage(app, "/").Body.String()
	for _, path := range tests {
		if !strings.Contains(footer, `href="`+path+`"`) {
			t.Errorf("footer does not link to %s", path)
		}

		response := getPage(app, path)
		if response.Code != http.StatusOK {
			t.Errorf("GET %s: got status %d, want %d", path, response.Code, http.StatusOK)
		}
		if !strings.Contains(response.Body.String(), "Draft") {
			t.Errorf("GET %s does not identify its content as a draft", path)
		}
	}
}
