-- | The names of the columns and of the kinds in the spreadsheets that people have.
module FinTrack.Goals.Spreadsheet.Columns
  ( Column (..)

    -- * Columns of a goal
  , name
  , kind
  , target
  , saved
  , monthly
  , deadline
  , created

    -- * Columns of a budget
  , category
  , month
  , limit

    -- * Words
  , kindNamed
  , isTotal
  )
where

import Data.Map.Strict (Map)
import Data.Map.Strict qualified as Map
import Data.Text (Text)
import FinTrack.Goals.Goal (Kind (..))
import FinTrack.Table.Header (Names)
import FinTrack.Table.Name (fold)

-- | What a column is for.
data Column = Column
  { usual :: Text
  -- ^ how the files of FinTrack name it
  , names :: Names
  -- ^ every name that it may have
  }

-- | What the goal is called.
name :: Column
name = Column "Nome" ["nome", "meta", "objetivo", "name", "goal", "titulo", "descricao"]

-- | Whether it is money to save or a debt to pay.
kind :: Column
kind = Column "Tipo" ["tipo", "type", "tipo da meta"]

-- | The amount to reach.
target :: Column
target =
  Column
    "Valor Alvo"
    ["valor alvo", "alvo", "valor da meta", "valor do objetivo", "target", "valor total", "valor"]

-- | The amount that it already has.
saved :: Column
saved =
  Column
    "Saldo Atual"
    [ "saldo atual"
    , "guardado"
    , "valor guardado"
    , "valor atual"
    , "acumulado"
    , "economizado"
    , "saved"
    , "saldo"
    ]

-- | The amount that goes to it every month.
monthly :: Column
monthly =
  Column "Aporte Mensal" ["aporte mensal", "aporte", "valor mensal", "por mes", "mensal", "monthly"]

-- | The month when it should be complete.
deadline :: Column
deadline =
  Column "Prazo" ["prazo", "data limite", "data alvo", "data final", "ate", "vencimento", "deadline"]

-- | The day when it was created.
created :: Column
created = Column "Criada em" ["criada em", "criado em", "data de criacao", "inicio", "created"]

-- | The category that a budget limits.
category :: Column
category = Column "Categoria" ["categoria", "envelope", "category"]

-- | The month of a budget.
month :: Column
month = Column "Mês" ["mes", "competencia", "month", "periodo", "mes ano"]

-- | The most that a category may spend in the month.
limit :: Column
limit =
  Column
    "Alocado"
    ["alocado", "limite", "orcamento", "orcado", "previsto", "limit", "budget", "valor"]

-- | The kind of a goal by what people call it.
kindNamed :: Text -> Maybe Kind
kindNamed text = Map.lookup (fold text) kinds

kinds :: Map Text Kind
kinds =
  Map.fromList $
    [(word, Reserve) | word <- ["reserva", "reserva de emergencia", "emergencia"]]
      <> [(word, Purchase) | word <- ["compra", "viagem", "sonho"]]
      <> [(word, Debt) | word <- ["divida", "dividas", "quitar divida"]]
      <> [(word, Investment) | word <- ["investimento", "investimentos", "aposentadoria"]]

-- | Whether a word names the line that sums the others.
isTotal :: Text -> Bool
isTotal text = fold text `elem` ["total", "totais", "total geral", "soma"]
