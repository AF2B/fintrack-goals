(ns ^:integration fintrack.goals.service.plans-test
  "The whole service, over a real PostgreSQL. The ledger is not there: it spends
   the same in every month, and does not answer about one of them."
  (:require
   [clojure.string :as str]
   [clojure.test :refer [deftest is use-fixtures]]
   [fintrack.goals.service.world :as world]
   [fintrack.identifier :as identifier]
   [fintrack.service.testing :as testing])
  (:import
   (java.util Arrays)))

(set! *warn-on-reflection* true)

(use-fixtures :once world/with-service)

(def ^:private megabyte (* 1024 1024))

;; What to send

(defn- goal
  ([target saved deadline]
   (goal target saved deadline {}))
  ([target saved deadline others]
   (merge {:name          " Viagem "
           :kind          "compra"
           :target_cents  target
           :saved_cents   saved
           :monthly_cents 0
           :deadline      deadline}
          others)))

(defn- create!
  "Creates a goal and returns its path."
  [person written]
  (let [reply (testing/ask person :post "/goals" written)]
    (is (= 201 (:status reply)))
    (str "/goals/" (:id (testing/data reply)))))

(defn- new-contribution
  [path]
  (str path "/contributions/" (identifier/create)))

(defn- contribute
  "Puts money in a goal and returns the status."
  [person path cents]
  (world/status person :put (new-contribution path) {:amount_cents cents}))

(defn- set-limit!
  [person place cents]
  (is (= 204
         (world/status person
                       :put
                       (str "/budgets/" place)
                       {:limit_cents cents}))))

;; What is there

(defn- goals
  [person]
  (world/fetch person "/goals"))

(defn- saved-of
  [person]
  (get-in (goals person) [:goals 0 :saved_cents]))

(defn- limits-in
  "Returns the limits of the two categories that the ledger knows."
  [person month]
  (map :limit_cents (:budgets (world/fetch person (str "/budgets/" month)))))

;; Goals

(deftest a-goal-is-created-changed-and-removed
  (let [person   (world/somebody)
        stranger (world/somebody)
        path     (create! person (goal 100000 20000 "2026-06"))]
    (is (= [422 ["deadline"]]
           (world/refused-fields person
                                 :post
                                 "/goals"
                                 (goal 100000 0 "2026-03"))))
    (is (= [422 ["target_cents"]]
           (world/refused-fields person :post "/goals" (goal 0 0 nil))))
    (let [found (goals person)]
      (is (= 1 (get-in found [:summary :count])))
      (is (= {:name "Viagem" :status "attention" :created_on "2026-04-15"}
             (select-keys (first (:goals found))
                          [:name :status :created_on]))))
    (is (= 204 (world/status person :put path (goal 50000 20000 nil))))
    (let [after (first (:goals (goals person)))]
      (is (= "in_progress" (:status after)))
      (is (contains? after :deadline))
      (is (nil? (:deadline after))))
    (is (= 404 (world/status stranger :put path (goal 1 0 nil))))
    (is (= 404 (world/status stranger :delete path)))
    (is (= 204 (world/status person :delete path)))
    (is (= 404 (world/status person :delete path)))
    (is (nil? (saved-of person)))))

(deftest an-edit-keeps-the-contribution-that-it-did-not-see
  (let [person  (world/somebody)
        path    (create! person (goal 1000 100 nil))
        editing (fn [saved seen]
                  (goal 2000 saved nil {:seen_saved_cents seen}))]
    (is (= 204 (contribute person path 50)))
    (is (= [409 "goal_changed"]
           (world/refusal person :put path (editing 100 100))))
    (is (= 150 (saved-of person)))
    (is (= 204 (world/status person :put path (editing 150 150))))
    (is (= 204 (world/status person :put path (goal 2000 0 nil))))
    (is (= 0 (saved-of person)))))

(deftest what-is-not-valid-is-told-by-name
  (let [person (world/somebody)]
    (is (= [422 ["name" "kind" "target_cents"]]
           (world/refused-fields person :post "/goals" {:name "a\u0000b"})))
    (is (= [400 "invalid_request"]
           (world/refusal person :post "/goals" {:name "a" :unknown true})))
    (is (= [400 "invalid_request"]
           (world/refusal person :post "/goals" {:kind "x"})))))

(deftest a-repeated-request-creates-one-goal
  (let [person      (world/somebody)
        stranger    (world/somebody)
        request-key (world/new-key)
        content     (goal 1000 0 "2026-12")
        once        #(world/once person "/goals" request-key %)
        created     (once content)
        again       (once content)]
    (is (= 201 (:status created) (:status again)))
    (is (= (testing/data created) (testing/data again)))
    (is (= [409 "already_sent"]
           (testing/refusal (once (goal 2000 0 "2026-12")))))
    (is (= [409 "already_sent"] (testing/refusal (once (goal 1000 0 nil)))))
    (is (= 400 (:status (world/once person "/goals" "x" content))))
    (is (= 201
           (:status (world/once person "/goals" (world/new-key) content))))
    (is (= 201 (:status (world/once stranger "/goals" request-key content))))
    (is (= 2 (get-in (goals person) [:summary :count])))))

;; Contributions

(deftest contributions-are-listed-and-taken-back
  (let [person   (world/somebody)
        stranger (world/somebody)
        path     (create! person (goal 1000 100 nil))
        listed   #(world/fetch person (str path "/contributions"))
        one      (new-contribution path)
        other    (new-contribution path)]
    (is (= [] (listed)))
    (is (= 204 (world/status person :put one {:amount_cents 400})))
    (is (= 204 (world/status person :put other {:amount_cents 9999})))
    (is (= [400 500] (sort (map :amount_cents (listed)))))
    (is (= "2026-04-15" (:date (first (listed)))))
    (is (= path (str "/goals/" (:goal_id (first (listed))))))
    (is (= 404 (world/status stranger :get (str path "/contributions"))))
    (is (= 404 (world/status stranger :delete one)))
    (is (= 204 (world/status person :delete other)))
    (is (= 404 (world/status person :delete other)))
    (is (= 500 (saved-of person)))
    (is (= 204 (world/status person :put path (goal 1000 50 nil))))
    (is (= 204 (world/status person :delete one)))
    (is (= 0 (saved-of person)))
    (is (= [] (listed)))))

(deftest a-repeated-contribution-counts-once
  (let [person   (world/somebody)
        stranger (world/somebody)
        path     (create! person (goal 1000 0 nil))
        one      (new-contribution path)]
    (dotimes [_ 2]
      (is (= 204 (world/status person :put one {:amount_cents 400}))))
    (is (= 400 (saved-of person)))
    (is (= [422 ["amount_cents"]]
           (world/refused-fields person
                                 :put
                                 (new-contribution path)
                                 {:amount_cents 0})))
    (is (= 204 (contribute person path 9999)))
    (let [found (goals person)]
      (is (= ["completed" 1000]
             [(get-in found [:goals 0 :status])
              (get-in found [:summary :saved_cents])])))
    (is (= [409 "goal_completed"]
           (world/refusal person
                          :put
                          (new-contribution path)
                          {:amount_cents 1})))
    (is (= 404
           (world/status person
                         :put
                         (str path "/contributions/" identifier/nobody)
                         {:amount_cents 1})))
    (is (= 404 (world/status stranger :put one {:amount_cents 1})))))

(deftest a-contribution-is-taken-from-what-the-month-asks-for
  (let [person (world/somebody)
        path   (create! person (goal 10000 0 nil {:monthly_cents 300}))
        left   #(get-in (goals person) [:summary :left_this_month_cents])]
    (is (= 300 (left)))
    (contribute person path 100)
    (contribute person path 50)
    (is (= 150 (left)))
    (contribute person path 400)
    (is (= 0 (left)))))

;; Budgets

(deftest a-budget-is-set-compared-and-removed
  (let [person    (world/somebody)
        status-in #(get-in (world/fetch person (str "/budgets/" %))
                           [:budgets 1 :status])]
    (is (= "none" (status-in "2026-04")))
    (set-limit! person "2026-04/outro" 10000)
    (is (= "warning" (status-in "2026-04")))
    (set-limit! person "2026-04/outro" 5000)
    (is (= "over" (status-in "2026-04")))
    (is (= "none" (status-in "2026-05")))
    (set-limit! person "2026-04/outro" 0)
    (is (= "none" (status-in "2026-04")))))

(deftest budgets-are-copied-from-the-last-month-that-has-any
  (let [person (world/somebody)
        copy   #(str "/budgets/" % "/copy")]
    (is (= [409 "nothing_to_copy"]
           (world/refusal person :post (copy "2026-04"))))
    (set-limit! person "2026-01/outro" 100)
    (set-limit! person "2026-02/outro" 200)
    (set-limit! person "2026-02/lazer" 300)
    (set-limit! person "2026-04/lazer" 400)
    (set-limit! person "2026-05/outro" 500)
    (is (= 204 (world/status person :post (copy "2026-04"))))
    (is (= [400 200] (limits-in person "2026-04")))
    (is (= [300 200] (limits-in person "2026-02")))
    (is (= [0 500] (limits-in person "2026-05")))
    (is (= [409 "nothing_to_copy"]
           (world/refusal person :post (copy "2026-04"))))
    (is (= [404 "not_found"] (world/refusal person :post (copy "x"))))))

(deftest budgets-that-are-not-valid
  (let [person  (world/somebody)
        unknown "/budgets/2026-04/custom-0199a000-0000-7000-8000-000000000000"]
    (is (= [422 ["limit_cents"]]
           (world/refused-fields person
                                 :put
                                 "/budgets/2026-04/outro"
                                 {:limit_cents -1})))
    (is (= [422 ["category"]]
           (world/refused-fields person :put unknown {:limit_cents 1})))
    (is (= 204 (world/status person :put unknown {:limit_cents 0})))
    (is (= 404
           (world/status person :put "/budgets/2026-04/x" {:limit_cents 1})))
    (is (= 404 (world/status person :get "/budgets/x")))
    (is (= 503
           (world/status person :get (str "/budgets/" world/broken-month))))))

(deftest usual-spending-comes-from-the-months-before
  (let [person (world/somebody)]
    (is (= {:months     3
            :categories [{:category "outro" :average_cents 9000}]}
           (world/fetch person "/budgets/2026-04/usual")))
    (is (= 200 (world/status person :get "/budgets/1900-01/usual")))
    (is (= 404 (world/status person :get "/budgets/x/usual")))
    (is (= 503 (world/status person :get "/budgets/2027-01/usual")))))

;; The spreadsheet

(deftest an-exported-file-can-be-imported
  (let [person (world/somebody)
        other  (world/somebody)]
    (create! person (goal 1000 100 "2026-12"))
    (set-limit! person "2026-04/outro" 5000)
    (create! other (goal 9999 0 nil))
    (let [reply (testing/ask person :get "/goals/file")]
      (is (= "attachment; filename=\"metas.xlsx\""
             (get-in reply [:headers "content-disposition"])))
      (dotimes [_ 2]
        (is (= 204 (world/status other :post "/goals/file" (:body reply))))))
    (let [found (goals other)]
      (is (= 1 (get-in found [:summary :count])))
      (is (= 100 (saved-of other))))
    (is (= [0 5000] (limits-in other "2026-04")))
    (let [refused (testing/ask other :post "/goals/file" "x")]
      (is (= 422 (:status refused)))
      (is (str/includes? (testing/text refused) "nenhuma aba")))))

(deftest goals-with-the-same-name-stay-apart
  (let [person (world/somebody)
        other  (world/somebody)]
    (create! person (goal 1000 100 nil))
    (create! person (goal 2000 200 nil))
    (let [before (goals person)
          file   (world/file-at person "/goals/file")]
      (is (= 204 (world/status person :post "/goals/file" file)))
      (is (= before (goals person)))
      (is (= 204 (world/status other :post "/goals/file" file)))
      (is (= 2 (get-in (goals other) [:summary :count]))))))

;; The backup

(deftest a-backup-brings-everything-back
  (let [person       (world/somebody)
        other        (world/somebody)
        path         (create! person (goal 1000 0 "2026-12"))
        contribution (new-contribution path)]
    (is (= 204 (world/status person :put contribution {:amount_cents 400})))
    (set-limit! person "2026-04/outro" 5000)
    (let [backup (world/fetch person "/backup")]
      (is (= 204 (world/status other :put "/backup?dry_run=true" backup)))
      (is (nil? (saved-of other)))
      (is (= 204 (world/status other :put "/backup" backup)))
      (is (= backup (world/fetch other "/backup"))))
    (is (= 204 (world/status other :put contribution {:amount_cents 400})))
    (is (= 400 (saved-of other)))))

(deftest a-refused-backup-changes-nothing
  (let [person (world/somebody)]
    (set-limit! person "2026-04/outro" 5000)
    (let [budget (first (:budgets (world/fetch person "/backup")))
          twice  {:budgets [budget budget]}]
      (is (= [422 ["budgets"]]
             (world/refused-fields person :put "/backup" twice)))
      (is (= 400 (world/status person :put "/backup?dry_run=x" twice)))
      (is (= [422 ["goals[0]" "contributions[0]" "budgets[1]"]]
             (world/refused-fields person
                                   :put
                                   "/backup"
                                   {:goals         [{}]
                                    :contributions [{}]
                                    :budgets       [budget {}]})))
      (is (= [0 5000] (limits-in person "2026-04"))))))

(defn- spaces
  "Returns an empty backup of a size."
  ^bytes [size]
  (doto (byte-array size)
    (Arrays/fill (byte \space))
    (aset-byte 0 (byte \{))
    (aset-byte (dec size) (byte \}))))

(deftest a-backup-may-be-larger-than-any-other-file
  (let [person (world/somebody)
        restore   #(world/status person :put "/backup" (spaces (inc %)))]
    (is (= 204 (restore (* 32 megabyte))))
    (is (= 413 (restore (* 64 megabyte))))))
