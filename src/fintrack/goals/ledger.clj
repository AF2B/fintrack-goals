(ns fintrack.goals.ledger
  "Asks the ledger what a person has and spends."
  (:require
   [fintrack.result :as result]
   [fintrack.service.client :as client]
   [fintrack.service.fields :as fields]
   [fintrack.service.json :as json]
   [fintrack.service.problem :as problem]
   [integrant.core :as ig]))

(def ^:private time-limit-ms 5000)

(def ^:private unavailable
  (problem/problem 502
                   "ledger_unavailable"
                   "The entries cannot be read now"))

(defn- part
  "Returns a reader of the fields of an object that matter here."
  [wanted]
  (let [read-part (fields/object wanted)
        names     (map (comp keyword json/field-name) (keys wanted))]
    (fn [value]
      (read-part (if (map? value)
                   (select-keys value names)
                   value)))))

(def ^:private category-list
  (fields/many (part {:id      (fields/required fields/category)
                      :label   (fields/required fields/text)
                      :icon    (fields/required fields/text)
                      :income  (fields/default fields/truth false)
                      :removed (fields/default fields/truth false)})))

(def ^:private month-of-entries
  (part {:spending
         (fields/required
          (fields/many
           (part {:category    (fields/required fields/category)
                  :total-cents (fields/required fields/integer)})))}))

(defn- asking
  "Returns a request to the ledger in the name of who asks."
  [request about]
  (merge (select-keys request [:owner :request-id]) about))

(defn- categories-of
  [client request]
  (client/fetch client
                (asking request {:path "/categories"})
                category-list))

(defn- spending-of
  [client
   request
   month]
  (result/attempt [{:keys [spending]}
                   (client/fetch client
                                 (asking request
                                         {:path  "/transactions"
                                          :query [["month" month]]})
                                 month-of-entries)]
    (into {} (map (juxt :category :total-cents)) spending)))

;; What the plans need from the ledger, as functions that a test may replace.
;; Each answer may be a failure, and each request tells who asks:
;; - :categories takes a request, and returns the known categories of its owner,
;;   the removed ones too
;; - :spending takes a request and a month, and returns the spending
(defmethod ig/init-key :fintrack.goals/ledger
  [_ {:keys [address]}]
  (let [client (client/create {:address       address
                               :time-limit-ms time-limit-ms
                               :on-failure    unavailable})]
    {:client     client
     :categories #(categories-of client %)
     :spending   #(spending-of client %1 %2)}))

(defmethod ig/halt-key! :fintrack.goals/ledger
  [_ {:keys [client]}]
  (client/close! client))
