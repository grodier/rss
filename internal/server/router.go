package server

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/grodier/rss/internal/rss"
)

func (s *Server) router() http.Handler {
	router := chi.NewRouter()

	// Outermost, so every response is logged, including those from recoverPanic
	// and CrossOriginProtection.
	router.Use(s.logRequest)
	// Right after logRequest, so the same responses are counted.
	router.Use(s.recordRequest)
	router.Use(s.serverTiming)
	router.Use(s.recoverPanic)

	// After logRequest and recoverPanic, so redirects are logged; before
	// everything else, so a request for another host never reaches a handler.
	router.Use(s.redirectToCanonicalHost)

	// Rejects cross-origin, non-safe browser requests using Sec-Fetch-Site/Origin.
	cop := http.NewCrossOriginProtection()
	cop.SetDenyHandler(http.HandlerFunc(s.forbiddenResponse))
	router.Use(cop.Handler)

	router.Use(s.commonHeaders)

	// Serves HEAD with the GET handler (upkeep side effects included).
	router.Use(middleware.GetHead)

	router.NotFound(s.notFoundResponse)
	router.MethodNotAllowed(s.methodNotAllowedResponse)

	router.Handle("/static/*", http.HandlerFunc(s.staticHandler))

	// The manifest needs no session, like /static: browsers fetch it without
	// cookies. It has its own handler because the file server would sniff
	// its type.
	router.Get("/manifest.webmanifest", s.manifestHandler)

	// Icons need no session, like /static: they aren't private.
	router.Get("/sites/{id}/icon", s.siteIconHandler)

	router.Get("/healthcheck", s.healthcheckHandler)

	// The real-user beacon needs no session, so a beacon never loads or saves
	// one: it carries no identifiers.
	router.Post("/rum", s.rumHandler)

	// Inbound email needs no session: its caller, the mail adapter, signs
	// each request. It sends no Origin or Sec-Fetch-Site, so
	// CrossOriginProtection lets it through.
	router.Post("/inbound/email", s.inboundEmailHandler)

	// The policy pages need no session: they're the same for everyone.
	router.Get("/privacy", s.privacyHandler)
	router.Get("/terms", s.termsHandler)

	// Shared timelines are public and need no session: their owner opted in,
	// and their links carry an unguessable token.
	router.Get("/shared/{token}", s.sharedTimelineHandler)
	router.Get("/shared/{token}/feed.atom", s.sharedFeedHandler)

	router.Group(func(r chi.Router) {
		r.Use(s.sessionManager.LoadAndSave)
		r.Use(s.authenticate)

		r.Group(func(r chi.Router) {
			r.Use(s.requireAuthentication, s.privateCache)
			r.Get("/feeds/{id}", s.feedHandler)
			r.Post("/feeds/{id}/refresh", s.feedRefreshHandler)
			r.Post("/feeds/{id}/subscribe", s.feedSubscribeHandler)
			r.Post("/feeds/{id}/unsubscribe", s.feedUnsubscribeHandler)
			r.Get("/feeds/{id}/unfollow", s.feedUnfollowHandler)
			r.Post("/feeds/{id}/follow-instead", s.feedFollowInsteadHandler)
			r.Post("/feeds/{id}/keep-emails", s.feedKeepEmailsHandler)
			r.Get("/feeds/{id}/edit", s.subscriptionEditHandler)
			r.Post("/feeds/{id}/edit", s.subscriptionEditPostHandler)
			r.Get("/feeds", s.feedsHandler)
			r.Get("/tags", s.tagsHandler)
			r.Post("/tags", s.tagCreateHandler)
			r.Get("/tags/{id}", s.tagHandler)
			r.Post("/tags/{id}/feeds", s.tagFeedsHandler)
			r.Post("/tags/{id}/rename", s.tagRenameHandler)
			r.Post("/tags/{id}/delete", s.tagDeleteHandler)
			r.Get("/timelines", s.timelinesHandler)
			r.Post("/timelines", s.timelineCreateHandler)
			r.Post("/timelines/order", s.timelineOrderHandler) // posted by reorder.ts after a reorder
			r.Get("/timelines/new", s.timelineNewHandler)
			r.Get("/timelines/all", s.allTimelineHandler) // Home, as / may show another tab
			r.Get("/timelines/{id}", s.timelineHandler)
			r.Get("/timelines/{id}/edit", s.timelineEditHandler)
			r.Post("/timelines/{id}/edit", s.timelineEditPostHandler)
			r.Post("/timelines/{id}/delete", s.timelineDeleteHandler)
			r.Post("/timelines/{id}/move", s.timelineMoveHandler)
			r.Get("/timelines/{id}/share", s.timelineSharePageHandler)
			r.Post("/timelines/{id}/share", s.timelineShareHandler)
			r.Post("/timelines/{id}/unshare", s.timelineUnshareHandler)
			r.Post("/timelines/{id}/share/new-link", s.timelineNewLinkHandler)
			r.Post("/timeline/seen", s.timelineSeenHandler)
			r.Get("/saved", s.savedHandler)
			// Clippings: /clip shows a link, POST /clippings adds it,
			// /clippings lists them, and an article page removes one.
			r.Get("/clip", s.clipHandler)
			r.Get("/clippings", s.clippingsHandler)
			r.Post("/clippings", s.clipCreateHandler)
			r.Get("/articles/{id}/remove", s.clippingRemoveConfirmHandler)
			r.Post("/articles/{id}/remove", s.clippingRemoveHandler)
			r.Get("/articles/{id}", s.articleHandler)
			r.Post("/articles/{id}/read", s.articleReadHandler)
			r.Post("/articles/{id}/image-failed", s.articleImageFailedHandler) // a beacon from image-fallback.ts
			r.Post("/articles/{id}/full", s.articleLoadFullHandler)
			r.Post("/articles/{id}/save", s.articleSaveHandler)
			r.Post("/articles/{id}/unsave", s.articleUnsaveHandler)
			r.Post("/articles/{id}/star", s.articleStarHandler)
			r.Post("/articles/{id}/unstar", s.articleUnstarHandler)
			r.Get("/sites/{id}", s.siteHandler)
			r.Get("/discover", s.discoverHandler)
			r.Get("/discover/sections/{slug}", s.discoverSectionHandler)
			r.Get("/discover/sections/{slug}/posts", s.discoverSectionPostsHandler)
			r.Post("/lookups", s.lookupCreateHandler)
			r.Get("/lookups/{id}", s.lookupHandler)
			r.Post("/lookups/{id}/retry", s.lookupRetryHandler)
			r.Get("/settings", s.settingsHandler)
			r.Get("/settings/account", s.settingsAccountHandler)
			r.Get("/settings/reading", s.settingsReadingHandler)
			r.Post("/settings/reading", s.settingsReadingFormHandler)
			r.Get("/settings/data", s.settingsDataHandler)
			r.Get("/settings/help", s.settingsHelpHandler)
			r.Get("/settings/name", s.settingsNameHandler)
			r.Post("/settings/name", s.settingsNameFormHandler)
			r.Get("/settings/password", s.settingsPasswordHandler)
			r.Post("/settings/password", s.settingsPasswordFormHandler)
			r.Get("/settings/email", s.settingsEmailHandler)
			r.Post("/settings/email", s.settingsEmailFormHandler)
			r.Post("/settings/log-out-others", s.logOutOthersHandler)
			r.Post("/settings/debug", s.settingsDebugFormHandler)
			r.Get("/settings/export", s.settingsExportHandler)
			r.Get("/settings/subscriptions.opml", s.exportOPMLHandler)
			r.Get("/settings/import", s.settingsImportHandler)
			r.Post("/settings/import", s.settingsImportFormHandler)
			r.Get("/settings/imports/{id}", s.importHandler)
			r.Get("/settings/delete", s.settingsDeleteHandler)
			r.Post("/settings/delete", s.settingsDeleteFormHandler)

			// Newsletters: a 404 for readers without them.
			r.Group(func(r chi.Router) {
				r.Use(s.requireFeature(rss.FeatureNewsletters))
				r.Get("/settings/newsletters", s.settingsNewslettersHandler)
				r.Post("/settings/newsletters/address", s.settingsNewsletterAddressHandler)
				// Held mail and blocks.
				r.Get("/settings/newsletters/held/{id}", s.heldEmailHandler)
				r.Post("/settings/newsletters/held/{id}/done", s.heldDoneHandler) // Dismiss
				r.Post("/settings/newsletters/held/{id}/confirm", s.heldConfirmHandler)
				// Home's notice of waiting confirmations.
				r.Post("/settings/newsletters/notice/hide", s.hideConfirmationNoticeHandler)
				r.Post("/settings/newsletters/held/{id}/follow", s.heldFollowHandler)
				r.Post("/settings/newsletters/held/{id}/block", s.heldBlockHandler)
				r.Get("/settings/newsletters/blocked", s.blockedSendersHandler)
				r.Post("/settings/newsletters/blocked/unblock", s.unblockHandler)
				// Sign up on a site's newsletter row.
				r.Post("/sites/{id}/newsletter/signup", s.newsletterSignupHandler)
			})
			r.Post("/confirm-email/resend", s.confirmResendHandler)

			r.Group(func(r chi.Router) {
				r.Use(s.requireDebug)
				r.Post("/debug/feeds/{id}/inspect", s.feedInspectHandler)
				r.Post("/debug/articles/{id}/inspect-page", s.articlePageInspectHandler)
				r.Post("/debug/sites/{id}/discover", s.siteDiscoverHandler)
			})
		})

		r.Group(func(r chi.Router) {
			r.Get("/login", s.loginHandler)
			r.Post("/login", s.loginFormHandler)
			r.Post("/logout", s.logoutHandler)

			r.Get("/confirm-email/done", s.confirmEmailDoneHandler)

			// The waitlist, for people without an account.
			r.Post("/waitlist", s.waitlistJoinHandler)
			r.Get("/waitlist/joined", s.waitlistJoinedHandler)

			r.Get("/password/forgot", s.forgotPasswordHandler)
			r.Post("/password/forgot", s.forgotPasswordFormHandler)
			r.Get("/password/forgot/sent", s.forgotPasswordSentHandler)

			// The routes email links open, whose URL or page carries a
			// token: every response, GET and POST, keeps it out of Referer
			// headers and caches.
			r.Group(func(r chi.Router) {
				r.Use(s.emailLink)

				// Signup, which an invite's link opens.
				r.Get("/signup", s.signupHandler)
				r.Post("/signup", s.signupFormHandler)

				// Email links work in any browser, logged in or not.
				r.Get("/confirm-email", s.confirmEmailHandler)
				r.Post("/confirm-email", s.confirmEmailFormHandler)
				r.Get("/email-change", s.emailChangeHandler)
				r.Post("/email-change", s.emailChangeFormHandler)

				// The waitlist's email links work in any browser, like the
				// others.
				r.Get("/waitlist/confirm", s.waitlistConfirmHandler)
				r.Post("/waitlist/confirm", s.waitlistConfirmFormHandler)
				r.Get("/waitlist/leave", s.waitlistLeaveHandler)
				r.Post("/waitlist/leave", s.waitlistLeaveFormHandler)

				r.Get("/password/reset", s.resetPasswordHandler)
				r.Post("/password/reset", s.resetPasswordFormHandler)
			})

			// Lets password managers send people to the change-password page
			// (https://w3c.github.io/webappsec-change-password-url/).
			// Outside requireAuthentication, so it redirects before any login,
			// and login's returnTo brings people back.
			r.Get("/.well-known/change-password", s.changePasswordWellKnownHandler)

			// One address, two pages that depend on the session (and the
			// landing page can carry a flash): no cache may keep either.
			r.With(s.privateCache).Get("/", s.homeHandler)
		})
	})

	return router
}
