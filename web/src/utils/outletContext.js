import { createContext, useContext } from 'react';

export const OutletContext = createContext(null);
export function useOutletContext() { return useContext(OutletContext); }
