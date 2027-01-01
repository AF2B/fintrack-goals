(ns fintrack.goals.spreadsheet-test
  (:require
   [borba.railway :as railway]
   [clojure.string :as str]
   [clojure.test :refer [deftest is]]
   [clojure.test.check.clojure-test :as check]
   [clojure.test.check.generators :as gen]
   [clojure.test.check.properties :as prop]
   [fintrack.calendar :as calendar]
   [fintrack.goals.goal :as goal]
   [fintrack.goals.spreadsheet :as spreadsheet]
   [fintrack.goals.spreadsheet.reading :as reading]
   [fintrack.identifier :as identifier]
   [fintrack.money :as money]
   [fintrack.table.writing :as writing]))

(set! *warn-on-reflection* true)

(def ^:private today (calendar/parse-date "2026-04-15"))
(def ^:private april (calendar/month-of today))

(defn- known
  [id label removed]
  {:id id :label label :icon "" :income false :removed removed})

(def ^:private categories
  [(known "outro" "Outro" false)
   (known "moradia" "Moradia" false)])

(defn- read-with
  [owned content]
  (reading/read-from owned today content))

(defn- text-of
  "Returns the content of a file with these lines."
  ^bytes [& lines]
  (.getBytes ^String (str/join (map #(str % "\n") lines)) "UTF-8"))

(defn- excel
  [sheet-name rows]
  (writing/workbook [{:name sheet-name :widths [] :rows rows}]))

(defn- labels
  [& texts]
  (mapv #(vector :label %) texts))

(defn- read-text
  [& lines]
  (read-with categories (apply text-of lines)))

(defn- problems
  "Returns the line and the column of each problem."
  [result]
  (when (railway/left? result)
    (map (juxt :line :column) (:lines (railway/unwrap result)))))

(deftest a-file-typed-by-hand
  (let [{:keys [goals budgets]}
        (read-with categories
                   (excel "Metas"
                          [(labels "tipo" "NOME" "Valor alvo" "Prazo")
                           [[:label "Reserva"]
                            [:label "Emergência"]
                            [:amount 100050]
                            [:day (calendar/parse-date "2026-12-01")]]
                           []]))]
    (is (= [[100050 "2026-12" today]]
           (map (juxt :target-cents (comp str :deadline) :created-on) goals)))
    (is (= [] budgets))))

(deftest every-problem-is-told
  (is (= (map #(vector 2 %) ["Nome" "Tipo" "Valor Alvo" "Prazo" "Criada em"])
         (problems (read-text "Nome;Tipo;Valor Alvo;Prazo;Criada em"
                              ";x;y;z;w"))))
  (is (= (map #(vector 2 %) ["Mês" "Categoria" "Alocado"])
         (problems (read-text "Categoria;Mês;Alocado" "padaria;2026-13;0"))))
  (is (= [[3 "Valor"]]
         (problems (read-text "Nome;Tipo;Valor" "A;Compra;10" "B;Compra;-1")))))

(deftest the-budget-of-a-removed-category-comes-back
  (let [removed "custom-00000000-0000-0001-0000-000000000001"
        budgets [{:month april :category removed :limit-cents 100}]]
    (is (= budgets
           (:budgets (read-with [(known removed "" true)]
                                (spreadsheet/write [] budgets)))))))

(deftest a-category-in-use-wins-over-a-removed-one-with-the-same-name
  (let [removed (known "custom-00000000-0000-0001-0000-000000000001" "Pets"
                       true)
        in-use  (known "custom-00000000-0000-0001-0000-000000000002"
                       "Pets"
                       false)]
    (doseq [owned [[removed in-use] [in-use removed]]]
      (is (= [(:id in-use)]
             (map :category
                  (:budgets (read-with owned
                                       (text-of "Categoria;Mês;Limite"
                                                "pets;2026-04;1")))))))))

(deftest the-line-of-the-total-is-left-out
  (doseq [lines [["Meta;Valor;Prazo"
                  "Viagem;5.000,00;dez/2026"
                  "Total;5.000,00;"]
                 ["Meta;Tipo;Valor"
                  "Viagem;Compra;5.000,00"
                  "TOTAL GERAL;;5.000,00"]
                 ["Meta;Tipo;Valor" "Total;Reserva;5.000,00"]]]
    (is (= 1 (count (:goals (apply read-text lines))))))
  (is (= 1
         (count (:budgets (read-text "Categoria;Mês;Limite"
                                     "outro;2026-04;100,00"
                                     "Total;;100,00"))))))

(deftest the-files-of-others
  (is (= [{:name          "Viagem"
           :kind          "compra"
           :target-cents  500000
           :saved-cents   120050
           :monthly-cents 0
           :deadline      (calendar/parse-month "2026-12")
           :created-on    today}]
         (:goals (read-text "Minhas metas"
                            "Objetivo;Valor;Guardado;Prazo"
                            "Viagem;R$ 5.000,00;1.200,50;dez/2026"
                            ";5.000,00;;"))))
  (is (= [{:month april :category "moradia" :limit-cents 150000}]
         (:budgets (read-text "month,category,limit"
                              "2026-04,MORADIA,1500.00")))))

(deftest other-files-are-refused
  (doseq [content [(text-of "x")
                   (text-of)
                   (excel "Plan1" [(labels "Nome")])
                   (excel "Metas" [(labels "Nome" "Valor")])]]
    (is (= [0] (map first (problems (read-with categories content)))))))

(def ^:private amounts
  "Small and large amounts."
  (gen/one-of [(gen/choose 1 1000000) (gen/choose 1 money/max-amount)]))

(check/defspec a-written-file-reads-back 50
  (prop/for-all [goal-name      (gen/such-that seq gen/string-alphanumeric)
                 kind           (gen/elements goal/kinds)
                 [target saved] (gen/let [target amounts
                                          saved  (gen/choose 0 target)]
                                  [target saved])
                 limit          amounts
                 months         (gen/choose 0 1000)]
    (let [deadline (calendar/add-months april months)
          written  {:name          goal-name
                    :kind          kind
                    :target-cents  target
                    :saved-cents   saved
                    :monthly-cents 0
                    :deadline      deadline
                    :created-on    today}
          budget   {:month deadline :category "outro" :limit-cents limit}]
      (= {:goals [written] :budgets [budget]}
         (read-with categories
                    (spreadsheet/write
                     [(assoc written :id identifier/nobody)]
                     [budget]))))))
