(ns fintrack.goals.service.world
  "What the tests of the whole service say again and again. Every test is about
   somebody new, so that they can run together."
  (:require
   [fintrack.identifier :as identifier]
   [fintrack.service.problem :as problem]
   [fintrack.service.testing :as testing])
  (:import
   (java.time Clock Instant ZoneOffset)))

(set! *warn-on-reflection* true)

(def today
  "The day of every test."
  "2026-04-15")

(def tomorrow
  "The day after it."
  "2026-04-16")

(def unknown-id
  "An identifier that names nothing."
  "00000000-0000-7000-8000-000000000000")

(def ^:private ^:dynamic *address* nil)

(def ^:private fixed-clock
  (Clock/fixed (Instant/parse (str today "T12:00:00Z")) ZoneOffset/UTC))

(def broken-month
  "The month that the ledger does not answer about."
  "2026-12")

(def ^:private ledger
  {:categories (fn [_request]
                 [{:id "lazer" :label "Lazer" :icon "🎮"}
                  {:id "outro" :label "Outro" :icon "📦"}])
   :spending   (fn [_request month]
                 (if (= broken-month (str month))
                   (problem/refuse problem/unavailable)
                   {"outro" 9000}))})

(defn with-service
  "Runs the tests of a namespace with the service answering.
   - run-tests: what runs them"
  [run-tests]
  (testing/serving
   {:source      "fintrack/goals/config.edn"
    :environment {"DATABASE_URL" (or (System/getenv "TEST_DATABASE_URL")
                                     (throw (ex-info "no TEST_DATABASE_URL"
                                                     {})))}
    :change      #(-> %
                      (update :ig/system
                              dissoc
                              :fintrack/clock
                              :fintrack.goals/ledger)
                      (update-in [:ig/system :service/components]
                                 assoc
                                 :clock fixed-clock
                                 :ledger ledger))}
   (fn [{:keys [address]}]
     (binding [*address* address]
       (run-tests)))))

(defn somebody
  "Returns a person who has nothing yet."
  []
  (testing/new-person *address*))

;; Asking

(defn fetch
  "Returns what an address tells.
   - person: who asks
   - path: the address"
  [person path]
  (testing/data (testing/ask person :get path)))

(defn status
  "Asks for something and returns the status of the answer.
   - person: who asks
   - method: the method
   - path: the address
   - body: what to send (optional)"
  ([person method path]
   (:status (testing/ask person method path)))
  ([person method path body]
   (:status (testing/ask person method path body))))

(defn refusal
  "Asks for something and returns the status and the code of the answer.
   - person: who asks
   - method: the method
   - path: the address
   - body: what to send (optional)"
  ([person method path]
   (testing/refusal (testing/ask person method path)))
  ([person method path body]
   (testing/refusal (testing/ask person method path body))))

(defn refused-fields
  "Asks for something and returns the status of the answer and the fields that
   it names.
   - person: who asks
   - method: the method
   - path: the address
   - body: what to send (optional)"
  ([person method path]
   (testing/refused-fields (testing/ask person method path)))
  ([person method path body]
   (testing/refused-fields (testing/ask person method path body))))

(defn once
  "Sends a request that has a name, so that it counts once.
   - person: who sends
   - path: the address
   - request-key: the name of the request
   - body: what to send"
  [person path request-key body]
  (testing/ask person :post path body {"Idempotency-Key" (str request-key)}))

(defn new-key
  "Returns the name of a request."
  []
  (str (identifier/create)))

(defn file-at
  "Returns the bytes that an address tells.
   - person: who asks
   - path: the address"
  ^bytes [person path]
  (:body (testing/ask person :get path)))
