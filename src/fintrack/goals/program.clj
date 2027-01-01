(ns fintrack.goals.program
  "The program of the service: what it is called, and where its configuration
   is."
  (:gen-class)
  (:require
   [fintrack.service.program :as program]))

(def service
  "The service, as a program with several of them takes it."
  {:name    "goals"
   :summary "Goals and budgets"
   :config  "fintrack/goals/config.edn"})

(defn -main
  "Runs the service alone.
   - arguments: the words of the command line"
  [& arguments]
  (program/start {:version "development" :services [service]} arguments))
