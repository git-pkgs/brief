defmodule Nif.MixProject do
  use Mix.Project

  def project do
    [app: :nif, version: "0.1.0", compilers: [:elixir_make] ++ Mix.compilers(),
     deps: [{:elixir_make, "~> 0.8", runtime: false}]]
  end
end
