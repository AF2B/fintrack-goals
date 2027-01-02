(ns fintrack.goals.ledger-test
  "The client of the ledger, as the configuration of the service starts it, in
   front of a ledger that this namespace plays."
  (:require
   [borba.core.system :as system]
   [borba.railway :as railway]
   [clojure.test :refer [deftest is]]
   [fintrack.identifier :as identifier]
   [fintrack.service.json :as json]
   [fintrack.service.settings :as settings]
   [integrant.core :as ig])
  (:import
   (com.sun.net.httpserver HttpExchange HttpHandler HttpServer)
   (java.net InetSocketAddress)))

(set! *warn-on-reflection* true)

(def ^:private any-database "postgres://nobody:nothing@127.0.0.1:1/goals")

(defn- start-ledger
  "Starts a ledger and returns it. It writes down the address and the owner of
   each request.
   - received: an atom with a vector
   - path->answer: the data that each path answers; any other one fails"
  ^HttpServer [received path->answer]
  (doto (HttpServer/create (InetSocketAddress. "127.0.0.1" 0) 0)
    (.createContext
     "/"
     (reify HttpHandler
       (handle [_ exchange]
         (let [asked   (.getRequestURI ^HttpExchange exchange)
               answer  (path->answer (.getPath asked))
               content ^bytes (json/write (or answer {}))]
           (swap! received conj [(str asked)
                                 (.getFirst (.getRequestHeaders
                                             ^HttpExchange exchange)
                                            "X-Owner-ID")])
           (.sendResponseHeaders ^HttpExchange exchange
                                 (if answer 200 500)
                                 (alength content))
           (with-open [body (.getResponseBody ^HttpExchange exchange)]
             (.write body content))))))
    (.start)))

(defn- with-client
  "Runs a scenario with the client that the configuration describes, and
   returns the requests that the ledger received."
  [path->answer scenario]
  (let [received (atom [])
        ledger   (start-ledger received path->answer)
        address  (str "http://127.0.0.1:" (.getPort (.getAddress ledger)))
        config   (-> {"DATABASE_URL" any-database
                      "LEDGER_URL"   address}
                     (settings/read-config "fintrack/goals/config.edn")
                     (update :ig/system select-keys [:fintrack.goals/ledger]))
        running  (system/init config)]
    (try
      (scenario (:fintrack.goals/ledger running))
      (finally
        (ig/halt! running)
        (.stop ledger 0)))
    @received))

(deftest the-ledger-tells-the-categories-and-the-spending
  (let [owner (identifier/create)
        ana   {:owner owner :request-id "one"}]
    (is (= [["/categories" (str owner)]
            ["/transactions?month=2026-04" (str owner)]]
           (with-client
             {"/categories"   [{:id    "lazer"
                                :label "Lazer"
                                :icon  "🎮"
                                :order 1}]
              "/transactions" {:summary  {}
                               :spending [{:category    "lazer"
                                           :total-cents 4500
                                           :share       10000}]}}
             (fn [{:keys [categories spending]}]
               (is (= (railway/right [{:id      "lazer"
                                       :label   "Lazer"
                                       :icon    "🎮"
                                       :income  false
                                       :removed false}])
                      (categories ana)))
               (is (= {"lazer" 4500}
                      (spending ana "2026-04")))))))))

(deftest a-ledger-that-fails-is-a-failure-with-its-reason
  (with-client {}
    (fn [{:keys [categories]}]
      (let [answer (categories {:owner      (identifier/create)
                                :request-id "one"})]
        (is (railway/left? answer))
        (is (= "ledger_unavailable" (:code (railway/unwrap answer))))))))
